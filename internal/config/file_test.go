package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempFile(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad_minimalHetznerHA(t *testing.T) {
	tskey := writeTempFile(t, "key", "tskey-client-EXAMPLE\n")
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: hetzner
workers: 2
ha_control: true
control_server_type: cpx22
worker_server_type: cpx22
locations: [nbg1, fsn1, hel1]
k3s_version: v1.31.0+k3s1
postgres:
  instances: 2
tailnet:
  enabled: true
  login_server: https://controlplane.tailscale.com
  tag: tag:bonsai
  auth_key_file: `+tskey+`
`)
	cc, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cc.Provider != "hetzner" || cc.Name != "smoke" || !cc.HAControl || cc.Workers != 2 {
		t.Fatalf("bad parse: %+v", cc)
	}
	if !cc.TailnetMode() {
		t.Fatal("expected tailnet mode")
	}
	if cc.ControlServerType != "cpx22" || cc.WorkerServerType != "cpx22" {
		t.Fatalf("server types not threaded: %+v", cc)
	}
	if len(cc.Locations) != 3 {
		t.Fatalf("locations: %+v", cc.Locations)
	}
	if cc.PostgresInstances != 2 {
		t.Fatalf("postgres.instances: %d", cc.PostgresInstances)
	}
}

func TestLoad_rejectsMissingAdminCIDRWhenNonTailnet(t *testing.T) {
	t.Setenv("BONSAI_ADMIN_CIDR", "") // no env fallback
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: hetzner
workers: 2
ha_control: true
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "admin_cidr") {
		t.Fatalf("expected admin_cidr error, got %v", err)
	}
}

func TestLoad_rejectsMalformedTailnetCred(t *testing.T) {
	bad := writeTempFile(t, "bad-key", "Client ID: foo\nNo tskey token anywhere\n")
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: hetzner
ha_control: true
tailnet:
  enabled: true
  login_server: https://controlplane.tailscale.com
  auth_key_file: `+bad+`
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "tskey-") {
		t.Fatalf("expected tskey- token error, got %v", err)
	}
}

func TestLoad_acceptsMultilinePasteWithTskey(t *testing.T) {
	// The exact format that broke bug #11 — Tailscale admin UI paste.
	paste := writeTempFile(t, "ts-paste", "Client ID: EXAMPLE\nClient secret: tskey-client-EXAMPLE\n")
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: hetzner
ha_control: true
tailnet:
  enabled: true
  login_server: https://controlplane.tailscale.com
  auth_key_file: `+paste+`
`)
	if _, err := Load(cfgPath); err != nil {
		t.Fatalf("Load: %v", err)
	}
}

func TestLoad_rejectsTailnetAuthOnWrongProvider(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: aws
ha_control: true
tailnet:
  enabled: true
  login_server: https://controlplane.tailscale.com
  auth_key_file: /tmp/whatever
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "auth_key_ssm") {
		t.Fatalf("expected auth_key_ssm error for aws, got %v", err)
	}
}

func TestLoad_rejectsUnknownFields(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: hetzner
admin_cidr: 1.2.3.4/32
mystery_field: oops
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "mystery_field") {
		t.Fatalf("expected unknown-field error, got %v", err)
	}
}

func TestLoad_defaultsPostgresVolumeSize(t *testing.T) {
	t.Setenv("BONSAI_ADMIN_CIDR", "1.2.3.4/32")
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: hetzner
admin_cidr: 1.2.3.4/32
`)
	cc, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cc.PostgresVolumeSize != DefaultPostgresVolumeSize {
		t.Fatalf("got %q, want default %q", cc.PostgresVolumeSize, DefaultPostgresVolumeSize)
	}
}

func TestLoad_acceptsExplicitPostgresVolumeSize(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: hetzner
admin_cidr: 1.2.3.4/32
postgres:
  volume_size: 200Gi
`)
	cc, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cc.PostgresVolumeSize != "200Gi" {
		t.Fatalf("got %q, want 200Gi", cc.PostgresVolumeSize)
	}
}

func TestLoad_rejectsMalformedPostgresVolumeSize(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: hetzner
admin_cidr: 1.2.3.4/32
postgres:
  volume_size: lots
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "volume_size") {
		t.Fatalf("expected volume_size parse error, got %v", err)
	}
}

func TestLoad_rejectsBelowMinimumPostgresVolumeSize(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: hetzner
admin_cidr: 1.2.3.4/32
postgres:
  volume_size: 100Mi
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "at least") {
		t.Fatalf("expected minimum-size error, got %v", err)
	}
}

func TestLoad_microvmPool(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: aws
admin_cidr: 1.2.3.4/32
microvm:
  enabled: true
  nodes: 2
  server_type: c8i.large
`)
	cc, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cc.MicroVMMode() || cc.MicroVMNodes != 2 || cc.MicroVMServerType != "c8i.large" {
		t.Fatalf("bad microvm parse: %+v", cc)
	}
}

func TestLoad_microvmAbsentDisabled(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: aws
admin_cidr: 1.2.3.4/32
`)
	cc, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cc.MicroVMMode() || cc.MicroVMNodes != 0 {
		t.Fatalf("expected microvm disabled, got %+v", cc)
	}
}

func TestLoad_rejectsMicrovmEnabledZeroNodes(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: aws
admin_cidr: 1.2.3.4/32
microvm:
  enabled: true
  server_type: c8i.large
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "nodes") {
		t.Fatalf("expected nodes error, got %v", err)
	}
}

func TestLoad_rejectsMicrovmOnHetzner(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: hetzner
admin_cidr: 1.2.3.4/32
microvm:
  enabled: true
  nodes: 2
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "hetzner") {
		t.Fatalf("expected hetzner-unsupported error, got %v", err)
	}
}

func TestLoad_rejectsMicrovmGravitonServerType(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: aws
admin_cidr: 1.2.3.4/32
microvm:
  enabled: true
  nodes: 1
  server_type: t4g.large
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "Graviton") {
		t.Fatalf("expected Graviton rejection, got %v", err)
	}
}

func TestLoad_rejectsMicrovmSubLargeServerType(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: aws
admin_cidr: 1.2.3.4/32
microvm:
  enabled: true
  nodes: 1
  server_type: c8i.medium
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), ".large") {
		t.Fatalf("expected .large floor error, got %v", err)
	}
}

func TestLoad_rejectsMicrovmMissingServerTypeOnAws(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: aws
admin_cidr: 1.2.3.4/32
microvm:
  enabled: true
  nodes: 1
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "server_type") {
		t.Fatalf("expected server_type-required error, got %v", err)
	}
}

func TestLoad_rejectsMicrovmOlderGenServerType(t *testing.T) {
	// 6th-gen Intel doesn't support nested virt; must be rejected.
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: aws
admin_cidr: 1.2.3.4/32
microvm:
  enabled: true
  nodes: 1
  server_type: c6i.large
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "7th/8th-gen") {
		t.Fatalf("expected older-gen rejection, got %v", err)
	}
}

func TestLoad_acceptsMicrovmValidAws(t *testing.T) {
	// Includes the cheaper flex + 7th-gen families AWS added after launch.
	for _, sku := range []string{"c8i.large", "m8i.xlarge", "r8i.2xlarge", "c7i-flex.large", "c8i-flex.large", "r8id.large", "x8i.large", "i7i.large"} {
		cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: aws
admin_cidr: 1.2.3.4/32
microvm:
  enabled: true
  nodes: 1
  server_type: `+sku+`
`)
		if _, err := Load(cfgPath); err != nil {
			t.Fatalf("sku %s: Load: %v", sku, err)
		}
	}
}

func TestLoad_acceptsLibvirtMicrovmNoServerType(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: libvirt
admin_cidr: 1.2.3.4/32
microvm:
  enabled: true
  nodes: 1
`)
	cc, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cc.MicroVMMode() {
		t.Fatalf("expected microvm mode on libvirt, got %+v", cc)
	}
}

func TestLoad_rejectsUnknownMicrovmField(t *testing.T) {
	cfgPath := writeTempFile(t, "bonsai.yaml", `
name: smoke
env: dev
provider: aws
admin_cidr: 1.2.3.4/32
microvm:
  enabled: true
  nodes: 1
  server_type: c8i.large
  mystery: oops
`)
	_, err := Load(cfgPath)
	if err == nil || !strings.Contains(err.Error(), "mystery") {
		t.Fatalf("expected unknown-field error, got %v", err)
	}
}
