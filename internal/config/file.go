package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
	"k8s.io/apimachinery/pkg/api/resource"
)

// DefaultPostgresVolumeSize is applied when bonsai.yaml leaves
// postgres.volume_size unset. Picked low so cost-conscious dev/staging
// clusters don't pre-allocate disk they won't use; bump per cluster as needed.
const DefaultPostgresVolumeSize = "10Gi"

// minPostgresVolumeSize is the floor we accept at load time. 1Gi is below
// every cloud provider's volume minimum (Hetzner is 10G, AWS gp3 is 1G), but
// even local-path on libvirt would struggle below this with WAL + base data.
var minPostgresVolumeSize = resource.MustParse("1Gi")

// fileConfig is the on-disk schema of bonsai.yaml. Lives next to the app
// source (committable) or under BONSAI_DATA_DIR/<name>-<env>/config.yaml
// (auto-discovered). User-editable; bonsai's own state lives elsewhere.
type fileConfig struct {
	Name       string   `yaml:"name"`
	Env        string   `yaml:"env"`
	Provider   string   `yaml:"provider"`
	Region     string   `yaml:"region"`
	Workers    int      `yaml:"workers"`
	HAControl  bool     `yaml:"ha_control"`
	AdminCIDR  string   `yaml:"admin_cidr"`
	K3sVersion string   `yaml:"k3s_version"`
	Locations  []string `yaml:"locations"`

	ControlServerType string `yaml:"control_server_type"`
	WorkerServerType  string `yaml:"worker_server_type"`

	Postgres struct {
		Instances  int    `yaml:"instances"`
		VolumeSize string `yaml:"volume_size"`
	} `yaml:"postgres"`

	Tailnet struct {
		Enabled     bool   `yaml:"enabled"`
		LoginServer string `yaml:"login_server"`
		Tag         string `yaml:"tag"`
		// Pick exactly one of the auth_key_* fields. Inline auth_key is
		// intentionally NOT supported — never commit a tskey-* to a config
		// file. Use auth_key_file (Hetzner) or auth_key_ssm (AWS).
		AuthKeyFile  string `yaml:"auth_key_file"`
		AuthKeySSM   string `yaml:"auth_key_ssm"`
		APITokenFile string `yaml:"api_token_file"`
	} `yaml:"tailnet"`

	MicroVM struct {
		Enabled bool `yaml:"enabled"`
		Nodes   int  `yaml:"nodes"`
		// ServerType is the x86 nested-virt SKU on AWS (c8i/m8i/r8i, .large+).
		// Ignored on libvirt today (node vcpu/mem come from the provider
		// default); Hetzner is unsupported entirely.
		ServerType string `yaml:"server_type"`
	} `yaml:"microvm"`
}

// Load reads + validates bonsai.yaml at path. Returns a ClusterConfig ready
// to hand to a provider. Validation surfaces the credential and admin-CIDR
// shape errors that previously silently broke cloud-init at boot time.
func Load(path string) (ClusterConfig, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return ClusterConfig{}, fmt.Errorf("read %s: %w", path, err)
	}
	var fc fileConfig
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&fc); err != nil {
		return ClusterConfig{}, fmt.Errorf("parse %s: %w", path, err)
	}

	cc := ClusterConfig{
		Provider:          fc.Provider,
		Name:              fc.Name,
		Env:               fc.Env,
		Region:            fc.Region,
		Workers:           fc.Workers,
		HAControl:         fc.HAControl,
		AdminCIDR:         fc.AdminCIDR,
		K3sVersion:        fc.K3sVersion,
		Locations:         fc.Locations,
		ControlServerType: fc.ControlServerType,
		WorkerServerType:  fc.WorkerServerType,
		PostgresInstances:  fc.Postgres.Instances,
		PostgresVolumeSize: fc.Postgres.VolumeSize,
		TailnetTag:        fc.Tailnet.Tag,
		MicroVMEnabled:    fc.MicroVM.Enabled,
		MicroVMNodes:      fc.MicroVM.Nodes,
		MicroVMServerType: fc.MicroVM.ServerType,
	}
	if fc.Tailnet.Enabled {
		cc.TailnetURL = fc.Tailnet.LoginServer
		cc.TailnetKeyFile = fc.Tailnet.AuthKeyFile
		cc.TailnetKeySSMPath = fc.Tailnet.AuthKeySSM
		cc.TailnetAPITokenFile = fc.Tailnet.APITokenFile
	}
	if cc.PostgresVolumeSize == "" {
		cc.PostgresVolumeSize = DefaultPostgresVolumeSize
	}

	if err := Validate(cc); err != nil {
		return cc, fmt.Errorf("validate %s: %w", path, err)
	}
	return cc, nil
}

// Validate enforces the invariants that earlier surfaced as silent boot-time
// breakage in real Hetzner smoke (bugs #11 + #12). Run after merging file +
// flag inputs, before the first cloud API call.
func Validate(cc ClusterConfig) error {
	if cc.Name == "" {
		return fmt.Errorf("name: required")
	}
	if cc.PostgresVolumeSize != "" {
		q, err := resource.ParseQuantity(cc.PostgresVolumeSize)
		if err != nil {
			return fmt.Errorf("postgres.volume_size %q: not a valid Kubernetes quantity (e.g. 10Gi, 200Gi): %w", cc.PostgresVolumeSize, err)
		}
		if q.Cmp(minPostgresVolumeSize) < 0 {
			return fmt.Errorf("postgres.volume_size %q: must be at least %s", cc.PostgresVolumeSize, minPostgresVolumeSize.String())
		}
	}
	switch cc.Provider {
	case "aws", "hetzner", "libvirt":
	default:
		return fmt.Errorf("provider: must be aws | hetzner | libvirt (got %q)", cc.Provider)
	}

	if err := validateMicroVM(cc); err != nil {
		return err
	}

	// Without tailnet, the operator's source CIDR is the only thing that
	// keeps SSH + the k8s API reachable after the cluster firewall locks
	// down. Refusing to grow without it prevents post-firewall lockout
	// (bug #12 from the Hetzner tailnet smoke).
	if !cc.TailnetMode() && cc.AdminCIDR == "" {
		// Allow env-var fallback for legacy invocations.
		if os.Getenv("BONSAI_ADMIN_CIDR") == "" {
			return fmt.Errorf("admin_cidr: required unless tailnet.enabled (set in config or BONSAI_ADMIN_CIDR env var)")
		}
	}

	// Tailnet shape: if any tailnet field set, all the required ones must be.
	tailnetTouched := cc.TailnetURL != "" || cc.TailnetKeyFile != "" || cc.TailnetKeySSMPath != ""
	if tailnetTouched {
		if cc.TailnetURL == "" {
			return fmt.Errorf("tailnet.login_server: required when tailnet enabled")
		}
		if cc.TailnetKeyFile == "" && cc.TailnetKeySSMPath == "" {
			return fmt.Errorf("tailnet: one of auth_key_file (Hetzner) or auth_key_ssm (AWS) required")
		}
		if cc.TailnetKeyFile != "" && cc.TailnetKeySSMPath != "" {
			return fmt.Errorf("tailnet: auth_key_file and auth_key_ssm are mutually exclusive")
		}
		switch cc.Provider {
		case "hetzner", "libvirt":
			if cc.TailnetKeyFile == "" {
				return fmt.Errorf("tailnet on %s: auth_key_file required (no managed parameter store)", cc.Provider)
			}
		case "aws":
			if cc.TailnetKeySSMPath == "" {
				return fmt.Errorf("tailnet on aws: auth_key_ssm required (avoid putting secrets in a local file)")
			}
		}
	}

	// File-based credential: validate at load time so cloud-init never sees
	// a malformed cred. Tailscale's admin UI puts a two-line "Client ID:
	// ...\nClient secret: tskey-..." block on the clipboard — the literal
	// newline then broke YAML block-scalar indentation in user-data and
	// cloud-init silently dropped ssh_keys (bug #11).
	if cc.TailnetKeyFile != "" {
		raw, err := os.ReadFile(cc.TailnetKeyFile)
		if err != nil {
			return fmt.Errorf("tailnet.auth_key_file: %w", err)
		}
		found := false
		for _, tok := range strings.Fields(string(raw)) {
			if strings.HasPrefix(tok, "tskey-client-") || strings.HasPrefix(tok, "tskey-auth-") {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("tailnet.auth_key_file %s: no tskey-client-* or tskey-auth-* token found", cc.TailnetKeyFile)
		}
	}

	if cc.TailnetAPITokenFile != "" {
		raw, err := os.ReadFile(cc.TailnetAPITokenFile)
		if err != nil {
			return fmt.Errorf("tailnet.api_token_file: %w", err)
		}
		found := false
		for _, tok := range strings.Fields(string(raw)) {
			if strings.HasPrefix(tok, "tskey-api-") {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("tailnet.api_token_file %s: no tskey-api-* token found", cc.TailnetAPITokenFile)
		}
	}

	return nil
}

// microVMFamilyPattern matches the EC2 families that expose nested KVM: x86
// Intel 7th/8th-gen c/m/r/x/i instances, optionally with the -flex or d suffix
// — e.g. c8i, m8i-flex, r8id, c7i-flex, x8i, i7i. Graviton (g-suffix),
// burstable (t-family), and older generations are rejected. AWS keeps
// expanding the supported set and exposes no DescribeInstanceTypes capability
// flag for nested virt, so this is a fail-fast heuristic for the obvious
// mistakes (Graviton, older gens); a rare unsupported SKU that slips through
// still fails at launch with AWS's own error.
var microVMFamilyPattern = regexp.MustCompile(`^[cmrxi][78]i(d|-flex)?$`)

// microVMTooSmallSizes are the EC2 sizes below the .large floor that nested
// virtualization requires.
var microVMTooSmallSizes = map[string]bool{"nano": true, "micro": true, "small": true, "medium": true}

// validateMicroVM enforces the Firecracker-pool invariants at load time so a
// bad SKU or unsupported provider fails before any cloud call — same fail-fast
// intent as catching a deprecated Hetzner server type in `bonsai plan`.
func validateMicroVM(cc ClusterConfig) error {
	if !cc.MicroVMEnabled {
		return nil
	}
	if cc.MicroVMNodes < 1 {
		return fmt.Errorf("microvm.nodes: must be >= 1 when microvm.enabled")
	}
	switch cc.Provider {
	case "aws", "libvirt":
	default:
		return fmt.Errorf("microvm: unsupported on %s (no nested KVM — needs a dedicated/bare-metal host)", cc.Provider)
	}
	// libvirt sizes the node locally today, so server_type is ignored there.
	if cc.Provider != "aws" {
		return nil
	}
	if cc.MicroVMServerType == "" {
		return fmt.Errorf("microvm.server_type: required on aws (x86 nested-virt SKU, e.g. c8i.large)")
	}
	family, size, ok := strings.Cut(cc.MicroVMServerType, ".")
	if !ok {
		return fmt.Errorf("microvm.server_type %q: expected an AWS instance type like c8i.large", cc.MicroVMServerType)
	}
	if !microVMFamilyPattern.MatchString(family) {
		return fmt.Errorf("microvm.server_type %q: AWS nested virtualization requires an x86 Intel 7th/8th-gen instance (c8i/m8i/r8i, incl. -flex or d, or c7i/m7i/r7i/x8i/i7i); Graviton, burstable, and older families are unsupported", cc.MicroVMServerType)
	}
	if microVMTooSmallSizes[size] {
		return fmt.Errorf("microvm.server_type %q: smallest nested-virt size is .large", cc.MicroVMServerType)
	}
	return nil
}
