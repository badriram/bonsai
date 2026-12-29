package aws

import (
	"bytes"
	"embed"
	"encoding/base64"
	"fmt"
	"text/template"
)

//go:embed userdata/*.tmpl
var userdataFS embed.FS

type serverVars struct {
	Name, Env, Region, ControlIP, BackupBucket string
}

type serverHAVars struct {
	Name, Env, Region, NLBDNS, BackupBucket string
}

type serverTailnetHAVars struct {
	Name, Env, Region, TailnetURL, TailnetKeySSMPath, TailnetTag string
}

type workerTailnetVars struct {
	Name, Env, Region, TailnetURL, TailnetKeySSMPath, TailnetTag string
}

type workerVars struct {
	Name, Env, Region, ControlPlaneURL string
}

type microVMWorkerVars struct {
	Name, Env, Region, ControlPlaneURL string
}

type builderVars struct {
	K3sVersion string
}

func renderServerUserData(v serverVars) (string, error) {
	return renderUserData("userdata/server.sh.tmpl", v)
}

func renderServerHAUserData(v serverHAVars) (string, error) {
	return renderUserData("userdata/server-ha.sh.tmpl", v)
}

func renderServerTailnetHAUserData(v serverTailnetHAVars) (string, error) {
	return renderUserData("userdata/server-tailnet-ha.sh.tmpl", v)
}

func renderWorkerTailnetUserData(v workerTailnetVars) (string, error) {
	return renderUserData("userdata/worker-tailnet.sh.tmpl", v)
}

func renderWorkerUserData(v workerVars) (string, error) {
	return renderUserData("userdata/worker.sh.tmpl", v)
}

func renderMicroVMWorkerUserData(v microVMWorkerVars) (string, error) {
	return renderUserData("userdata/microvm-worker.sh.tmpl", v)
}

func renderBuilderUserData(v builderVars) (string, error) {
	return renderUserData("userdata/builder.sh.tmpl", v)
}

func renderUserData(path string, v any) (string, error) {
	raw, err := userdataFS.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	tmpl, err := template.New(path).Parse(string(raw))
	if err != nil {
		return "", fmt.Errorf("parse %s: %w", path, err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, v); err != nil {
		return "", fmt.Errorf("execute %s: %w", path, err)
	}
	// EC2 user-data must be base64-encoded for RunInstances / launch templates.
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}
