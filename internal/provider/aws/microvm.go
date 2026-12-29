package aws

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	bcfg "github.com/badriram/bonsai/internal/config"
)

// microVMRootVolumeGB sizes the pool node's root disk. Kata-static (~1.5 GB),
// the devmapper thin-pool backing files, and container images need well more
// than the Ubuntu AMI's default ~8 GB.
const microVMRootVolumeGB = 40

// ensureMicroVMPool provisions the Firecracker microVM node pool: an x86 Ubuntu
// ASG whose instances launch with nested virtualization enabled, install Kata +
// Firecracker at boot, and join k3s already tainted bonsai.io/microvm=true so
// only kata-fc pods land on them. Runs alongside the normal (arm64 AL2023)
// worker ASG.
func (p *Provider) ensureMicroVMPool(ctx context.Context, cfg bcfg.ClusterConfig, net vpcInfra, instanceProfile, controlPlaneURL string) error {
	ltID, ltVersion, err := p.ensureMicroVMLaunchTemplate(ctx, cfg, net, instanceProfile, controlPlaneURL)
	if err != nil {
		return fmt.Errorf("microvm launch template: %w", err)
	}
	return p.ensureASG(ctx, cfg.Name, cfg.Env, "microvm", "microvm", ltID, ltVersion, int32(cfg.MicroVMNodes), strings.Join(net.SubnetIDs, ","))
}

func (p *Provider) ensureMicroVMLaunchTemplate(ctx context.Context, cfg bcfg.ClusterConfig, net vpcInfra, instanceProfile, controlPlaneURL string) (id, version string, err error) {
	ltName := "bonsai-" + cfg.Name + "-" + cfg.Env + "-microvm"
	amiID, err := p.resolveMicroVMAMI(ctx)
	if err != nil {
		return "", "", err
	}
	userData, err := renderMicroVMWorkerUserData(microVMWorkerVars{
		Name: cfg.Name, Env: cfg.Env, Region: p.awsCfg.Region, ControlPlaneURL: controlPlaneURL,
	})
	if err != nil {
		return "", "", err
	}

	ltData := &ec2types.RequestLaunchTemplateData{
		ImageId:      aws.String(amiID),
		InstanceType: ec2types.InstanceType(cfg.MicroVMServerType),
		CpuOptions: &ec2types.LaunchTemplateCpuOptionsRequest{
			NestedVirtualization: ec2types.NestedVirtualizationSpecificationEnabled,
		},
		SecurityGroupIds: []string{net.SGWorker},
		IamInstanceProfile: &ec2types.LaunchTemplateIamInstanceProfileSpecificationRequest{
			Name: aws.String(instanceProfile),
		},
		UserData: aws.String(userData),
		BlockDeviceMappings: []ec2types.LaunchTemplateBlockDeviceMappingRequest{
			{
				DeviceName: aws.String("/dev/sda1"), // Ubuntu HVM root device
				Ebs: &ec2types.LaunchTemplateEbsBlockDeviceRequest{
					VolumeSize:          aws.Int32(microVMRootVolumeGB),
					VolumeType:          ec2types.VolumeTypeGp3,
					DeleteOnTermination: aws.Bool(true),
				},
			},
		},
		MetadataOptions: &ec2types.LaunchTemplateInstanceMetadataOptionsRequest{
			HttpTokens:              ec2types.LaunchTemplateHttpTokensStateRequired,
			HttpPutResponseHopLimit: aws.Int32(2),
			HttpEndpoint:            ec2types.LaunchTemplateInstanceMetadataEndpointStateEnabled,
		},
		TagSpecifications: []ec2types.LaunchTemplateTagSpecificationRequest{
			{ResourceType: ec2types.ResourceTypeInstance, Tags: clusterTags(cfg.Name, cfg.Env, "microvm")},
		},
	}

	existing, err := p.ec2.DescribeLaunchTemplates(ctx, &ec2.DescribeLaunchTemplatesInput{
		LaunchTemplateNames: []string{ltName},
	})
	if err == nil && len(existing.LaunchTemplates) > 0 {
		nv, err := p.ec2.CreateLaunchTemplateVersion(ctx, &ec2.CreateLaunchTemplateVersionInput{
			LaunchTemplateName: aws.String(ltName),
			LaunchTemplateData: ltData,
		})
		if err != nil {
			return "", "", fmt.Errorf("new microvm launch template version: %w", err)
		}
		ltID := aws.ToString(nv.LaunchTemplateVersion.LaunchTemplateId)
		_, _ = p.ec2.ModifyLaunchTemplate(ctx, &ec2.ModifyLaunchTemplateInput{
			LaunchTemplateId: aws.String(ltID),
			DefaultVersion:   aws.String(fmt.Sprint(*nv.LaunchTemplateVersion.VersionNumber)),
		})
		return ltID, "$Default", nil
	}

	created, err := p.ec2.CreateLaunchTemplate(ctx, &ec2.CreateLaunchTemplateInput{
		LaunchTemplateName: aws.String(ltName),
		LaunchTemplateData: ltData,
		TagSpecifications: []ec2types.TagSpecification{
			tagSpec(ec2types.ResourceTypeLaunchTemplate, cfg.Name, cfg.Env, "microvm-lt"),
		},
	})
	if err != nil {
		return "", "", fmt.Errorf("create microvm launch template: %w", err)
	}
	return aws.ToString(created.LaunchTemplate.LaunchTemplateId), "$Default", nil
}
