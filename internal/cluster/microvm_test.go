package cluster

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestKataRuntimeClass_handlerAndScheduling(t *testing.T) {
	rc := kataRuntimeClass()

	if rc.Name != "kata-fc" || rc.Handler != "kata-fc" {
		t.Fatalf("name/handler: got %q/%q, want kata-fc/kata-fc", rc.Name, rc.Handler)
	}
	if rc.Scheduling == nil {
		t.Fatal("scheduling nil — pods would not auto-place on the microVM pool")
	}
	if got := rc.Scheduling.NodeSelector[MicroVMLabelKey]; got != MicroVMLabelValue {
		t.Fatalf("nodeSelector[%s]: got %q, want %q", MicroVMLabelKey, got, MicroVMLabelValue)
	}
	if len(rc.Scheduling.Tolerations) != 1 {
		t.Fatalf("expected exactly one toleration, got %d", len(rc.Scheduling.Tolerations))
	}
	tol := rc.Scheduling.Tolerations[0]
	if tol.Key != MicroVMLabelKey || tol.Value != MicroVMLabelValue ||
		tol.Operator != corev1.TolerationOpEqual || tol.Effect != corev1.TaintEffectNoSchedule {
		t.Fatalf("toleration does not match the pool taint: %+v", tol)
	}
}
