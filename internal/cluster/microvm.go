package cluster

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	nodev1 "k8s.io/api/node/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// The Firecracker worker pool is marked with a label + a NoSchedule taint that
// microVM nodes register with at k3s-agent join time. The kata-fc RuntimeClass
// below carries the matching nodeSelector + toleration in its scheduling block,
// so a pod that sets `runtimeClassName: kata-fc` is automatically placed on a
// microVM node and tolerates the taint — while normal pods (no toleration)
// stay off the pool. Workloads opt into Firecracker isolation without writing
// any placement rules by hand.
const (
	MicroVMLabelKey   = "bonsai.io/microvm"
	MicroVMLabelValue = "true"
	KataRuntimeClass  = "kata-fc"
)

// kataRuntimeClass is the desired kata-fc RuntimeClass. Pure builder so its
// handler + scheduling can be asserted without a cluster.
func kataRuntimeClass() *nodev1.RuntimeClass {
	return &nodev1.RuntimeClass{
		ObjectMeta: metav1.ObjectMeta{Name: KataRuntimeClass},
		Handler:    KataRuntimeClass,
		Scheduling: &nodev1.Scheduling{
			NodeSelector: map[string]string{MicroVMLabelKey: MicroVMLabelValue},
			Tolerations: []corev1.Toleration{{
				Key:      MicroVMLabelKey,
				Operator: corev1.TolerationOpEqual,
				Value:    MicroVMLabelValue,
				Effect:   corev1.TaintEffectNoSchedule,
			}},
		},
	}
}

// ensureKataRuntimeClass create-or-updates the kata-fc RuntimeClass. Idempotent
// so it's safe to re-run on every grow.
func ensureKataRuntimeClass(ctx context.Context, k8s kubernetes.Interface) error {
	desired := kataRuntimeClass()
	existing, err := k8s.NodeV1().RuntimeClasses().Get(ctx, KataRuntimeClass, metav1.GetOptions{})
	if errors.IsNotFound(err) {
		_, err := k8s.NodeV1().RuntimeClasses().Create(ctx, desired, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	desired.ResourceVersion = existing.ResourceVersion
	_, err = k8s.NodeV1().RuntimeClasses().Update(ctx, desired, metav1.UpdateOptions{})
	return err
}
