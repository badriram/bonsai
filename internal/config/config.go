package config

// ClusterConfig is the input every provider receives. Same shape on every cloud.
// Populated from bonsai.yaml (preferred) or CLI flags + env vars (legacy).
type ClusterConfig struct {
	Provider string
	Name     string
	Env      string
	Region   string
	Workers  int

	// ControlServerType / WorkerServerType let operators pick provider-specific
	// SKUs (Hetzner: cax21 for bigger arm, ccx13 for more memory; AWS: t4g.medium
	// for headroom). Empty string means "use the provider's compiled-in default"
	// — cpx22 on Hetzner today, t4g.small on AWS. Control and worker are
	// distinct so a team can size up workers without paying for bigger control
	// nodes (or vice versa).
	ControlServerType string
	WorkerServerType  string

	// Locations is the placement list. For Hetzner HA control plane: the 3
	// locations to spread across (default nbg1/fsn1/hel1). For Hetzner single
	// node: the first entry, otherwise Region falls back to defaultLocation.
	// For AWS: ignored today (provider picks AZs from the region). Empty
	// means "provider default".
	Locations []string

	// K3sVersion overrides the compiled-in pinned k3s release. Format matches
	// k3s github tags: "v1.31.0+k3s1". Empty means "use bonsai's pinned
	// default" — bump this per cluster to test newer releases ahead of a
	// global default bump.
	K3sVersion string

	// PostgresInstances is the CNPG cluster replica count. Default 2 (1 primary
	// + 1 standby). Set to 1 for dev/staging to halve postgres cost, 3 for
	// production with synchronous replication and HA failover.
	PostgresInstances int

	// PostgresVolumeSize is the per-instance PVC size as a Kubernetes Quantity
	// (e.g. "10Gi", "200Gi"). Default "10Gi". On AWS and Hetzner, bumping
	// this triggers an online PVC expansion (CSI supports it). On libvirt,
	// storage is qcow2-thin-provisioned upfront at provision time — runtime
	// bumps are refused at `plan` time. Shrinking is never honored (storage
	// is kept at max(declared, existing) to prevent data loss).
	PostgresVolumeSize string

	// HAControl, when true, provisions a 3-node embedded-etcd control plane
	// across multiple AZs behind a load balancer instead of a single EC2 with
	// an Elastic IP. Survives instance + AZ failure. Adds ~$60/month of
	// infra cost (NLB + 2 extra t3.small + multi-AZ data) — opt-in.
	HAControl bool

	// TailnetURL is the headscale/tailscale login server. When both this and
	// TailnetKeySSMPath are set, every node joins the operator's tailnet on
	// boot and the cluster API + worker join URL use a tailnet hostname
	// instead of public IPs. NLB and admin-CIDR machinery are skipped.
	TailnetURL string

	// TailnetKeySSMPath is the SSM parameter path holding the credential nodes
	// use to register with the tailnet. Two flavors supported:
	//   - OAuth client secret (recommended): tskey-client-... — Bonsai appends
	//     ?ephemeral=true&preauthorized=true so each node mints its own
	//     one-shot ephemeral key and is auto-pruned from the tailnet on death.
	//     Requires TailnetTag to be set and matching the OAuth client's tag
	//     scope + ACL.
	//   - Reusable pre-auth key: tskey-auth-... — used as-is. Key's baked-in
	//     tags/ephemerality apply. Operator owns rotation (max 90d lifetime).
	TailnetKeySSMPath string

	// TailnetTag is the device tag nodes advertise (e.g. "tag:bonsai"). Must
	// be defined in the operator's tailnet ACL. Required when using an OAuth
	// client secret; ignored for pre-auth keys (those have the tag baked in).
	TailnetTag string

	// TailnetKeyFile is the local-filesystem path holding the tailnet credential
	// (OAuth client secret or pre-auth key, single line). Same role as
	// TailnetKeySSMPath but for providers without a managed parameter store
	// (Hetzner). Bonsai reads it once at grow time and bakes the value into
	// cloud-init user-data; rotation is the operator's job. Exactly one of
	// TailnetKeySSMPath / TailnetKeyFile should be set.
	TailnetKeyFile string

	// TailnetAPITokenFile is the local-filesystem path holding a Tailscale
	// management API token (tskey-api-*). Used by `bonsai destroy` to prune
	// the cluster's device registrations from the operator's tailnet via the
	// management API; optional. When unset, destroy still succeeds but warns
	// that the operator must prune devices manually from the admin UI (or
	// wait for ephemeral keys to age them out).
	TailnetAPITokenFile string

	// AdminCIDR is the operator's source CIDR that the cluster firewall lets
	// through to 22 (SSH) and 6443 (k8s API). Required UNLESS TailnetMode is
	// true. Falls back to BONSAI_ADMIN_CIDR env var when empty so the env-var
	// workflow keeps working alongside the config-file workflow.
	AdminCIDR string

	// MicroVM* describe an opt-in second worker pool whose nodes run workloads
	// in Firecracker microVMs (Kata Containers, exposed as the `kata-fc`
	// RuntimeClass). It sits alongside the normal (Alpine) worker pool: normal
	// pods keep landing on cheap shared-kernel nodes; only pods that set
	// `runtimeClassName: kata-fc` land on the tainted microVM nodes. The pool
	// is x86-only and glibc-native (Ubuntu) because Kata's binaries are glibc
	// and, on AWS, nested KVM is only exposed on x86 c8i/m8i/r8i instances.
	MicroVMEnabled    bool
	MicroVMNodes      int
	MicroVMServerType string
}

// MicroVMMode returns true when the cluster should provision the Firecracker
// microVM worker pool.
func (c ClusterConfig) MicroVMMode() bool {
	return c.MicroVMEnabled && c.MicroVMNodes > 0
}

// TailnetMode returns true when the cluster should join an operator-owned
// tailnet instead of exposing a public API endpoint.
func (c ClusterConfig) TailnetMode() bool {
	return c.TailnetURL != "" && (c.TailnetKeySSMPath != "" || c.TailnetKeyFile != "")
}

// SSMPathPrefix returns the canonical SSM Parameter Store prefix for a cluster's
// outputs: /bonsai/<name>/<env>/
func (c ClusterConfig) SSMPathPrefix() string {
	return "/bonsai/" + c.Name + "/" + c.Env + "/"
}
