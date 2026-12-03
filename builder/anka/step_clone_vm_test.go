package anka

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/hashicorp/packer-plugin-sdk/common"
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/veertuinc/packer-plugin-veertu-anka/client"
	mocks "github.com/veertuinc/packer-plugin-veertu-anka/mocks"
	"gotest.tools/v3/assert"
)

var (
	sourceShowResponse     client.ShowResponse
	clonedShowResponse     client.ShowResponse
	clonedDescribeResponse client.DescribeResponse
)

func TestCloneVMRun(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	defer mockCtrl.Finish()
	ankaClient := mocks.NewMockClient(mockCtrl)
	ankaUtil := mocks.NewMockUtil(mockCtrl)

	step := StepCloneVM{}
	ui := packer.TestUi(t)
	ctx := context.Background()
	state := new(multistep.BasicStateBag)

	state.Put("ui", ui)
	state.Put("client", ankaClient)
	state.Put("util", ankaUtil)

	err := json.Unmarshal(json.RawMessage(`{ "UUID": "1234-abcdef-hijk-5678", "Name": "source_foo" }`), &sourceShowResponse)
	if err != nil {
		t.Fail()
	}

	err = json.Unmarshal(json.RawMessage(`{ "Name": "foo", "UUID": "1234-hijk-abcdef-5678" }`), &clonedShowResponse)
	if err != nil {
		t.Fail()
	}

	t.Run("clone vm", func(t *testing.T) {
		config := &Config{
			VMName:       "foo",
			SourceVMName: "source_foo",
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
		}

		step.vmName = config.VMName

		mockui := &packer.MockUi{}
		state.Put("ui", mockui)
		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().Exists(config.SourceVMName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		stepAction := step.Run(ctx, state)

		assert.Equal(t, multistep.ActionContinue, stepAction)

		expectedShowLog := "anka show (post-clone): name=foo uuid=1234-hijk-abcdef-5678"
		foundShowLog := false
		for _, msg := range mockui.SayMessages {
			if msg.Message == expectedShowLog {
				foundShowLog = true
				break
			}
		}
		assert.Assert(t, foundShowLog, "expected Packer UI to log %q, got %#v", expectedShowLog, mockui.SayMessages)

		state.Put("ui", ui)
	})

	t.Run("clone vm when no vm_name was provided in config", func(t *testing.T) {
		config := &Config{
			SourceVMName: "source_foo",
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
		}

		step.vmName = fmt.Sprintf("%s-%s", config.SourceVMName, "ABCDEabcde")

		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaUtil.EXPECT().RandSeq(10).Return("ABCDEabcde").Times(1),
			ankaClient.EXPECT().Exists(config.SourceVMName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		mockui := packer.MockUi{}
		mockui.Say(fmt.Sprintf("Cloning source VM %s into a new virtual machine: %s", sourceShowResponse.Name, step.vmName))

		stepAction := step.Run(ctx, state)

		assert.Equal(t, mockui.SayMessages[0].Message, "Cloning source VM source_foo into a new virtual machine: source_foo-ABCDEabcde")
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("clone vm with packer force", func(t *testing.T) {
		config := &Config{
			VMName:       "foo",
			SourceVMName: "source_foo",
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
				PackerForce:       true,
			},
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		// force delete
		gomock.InOrder(
			ankaClient.EXPECT().Exists(step.vmName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Delete(client.DeleteParams{VMName: step.vmName}).Return(nil).Times(1),
		)

		gomock.InOrder(
			ankaClient.EXPECT().Exists(config.SourceVMName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		mockui := packer.MockUi{}
		mockui.Say(fmt.Sprintf("Cloning source VM %s into a new virtual machine: %s", sourceShowResponse.Name, step.vmName))
		mockui.Say(fmt.Sprintf("Deleting existing virtual machine %s", step.vmName))

		stepAction := step.Run(ctx, state)

		assert.Equal(t, mockui.SayMessages[0].Message, "Cloning source VM source_foo into a new virtual machine: foo")
		assert.Equal(t, mockui.SayMessages[1].Message, "Deleting existing virtual machine foo")
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("clone vm when source vm does not exist locally it should pull from registry", func(t *testing.T) {
		config := &Config{
			VMName:       "foo",
			SourceVMName: "source_foo",
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
		}
		sourceVMTag := ""
		registryParams := client.RegistryParams{}
		registryPullParams := client.RegistryPullParams{
			VMID:   config.SourceVMName,
			Tag:    sourceVMTag,
			Local:  false,
			Shrink: false,
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().Exists(config.SourceVMName).Return(false, nil).Times(1),
			ankaClient.EXPECT().RegistryPull(registryParams, registryPullParams, gomock.Any()).Return(nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		mockui := packer.MockUi{}
		mockui.Say(fmt.Sprintf("Cloning source VM %s into a new virtual machine: %s", sourceShowResponse.Name, step.vmName))

		stepAction := step.Run(ctx, state)

		assert.Equal(t, mockui.SayMessages[0].Message, "Cloning source VM source_foo into a new virtual machine: foo")
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("clone vm when source vm does not exist at all it should throw error", func(t *testing.T) {
		config := &Config{
			VMName:       "foo",
			SourceVMName: "source_foo",
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
		}
		sourceVMTag := ""
		registryParams := client.RegistryParams{}
		registryPullParams := client.RegistryPullParams{
			VMID:   config.SourceVMName,
			Tag:    sourceVMTag,
			Local:  false,
			Shrink: false,
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().Exists(config.SourceVMName).Return(false, nil).Times(1),
			ankaClient.EXPECT().
				RegistryPull(registryParams, registryPullParams, gomock.Any()).
				Return(fmt.Errorf("failed to pull vm %v with latest tag from registry (make sure to add it as the default: https://docs.veertu.com/anka/intel/command-line-reference/#registry-add)", config.SourceVMName)).
				Times(1),
			ankaUtil.EXPECT().
				StepError(ui, state, fmt.Errorf("failed to pull vm %v with latest tag from registry (make sure to add it as the default: https://docs.veertu.com/anka/intel/command-line-reference/#registry-add)", config.SourceVMName)).
				Return(multistep.ActionHalt).
				Times(1),
		)

		stepAction := step.Run(ctx, state)

		assert.Equal(t, multistep.ActionHalt, stepAction)
	})

	t.Run("clone vm with always fetch flag should only pull from anka registry", func(t *testing.T) {
		config := &Config{
			AlwaysFetch:  true,
			VMName:       "foo",
			SourceVMName: "source_foo",
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
		}
		sourceVMTag := ""
		registryParams := client.RegistryParams{}
		registryPullParams := client.RegistryPullParams{
			VMID:   config.SourceVMName,
			Tag:    sourceVMTag,
			Local:  false,
			Shrink: false,
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().RegistryPull(registryParams, registryPullParams, gomock.Any()).Return(nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		mockui := packer.MockUi{}
		mockui.Say(fmt.Sprintf("Pulling source VM %s with latest tag from Anka Registry", config.SourceVMName))
		mockui.Say(fmt.Sprintf("Cloning source VM %s into a new virtual machine: %s", sourceShowResponse.Name, step.vmName))

		stepAction := step.Run(ctx, state)

		assert.Equal(t, mockui.SayMessages[0].Message, "Pulling source VM source_foo with latest tag from Anka Registry")
		assert.Equal(t, mockui.SayMessages[1].Message, "Cloning source VM source_foo into a new virtual machine: foo")
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("pull from anka registry with specific tag", func(t *testing.T) {
		sourceVMTag := "vanilla"
		config := &Config{
			AlwaysFetch:  true,
			VMName:       "foo",
			SourceVMName: "source_foo",
			SourceVMTag:  sourceVMTag,
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
		}
		registryParams := client.RegistryParams{}
		registryPullParams := client.RegistryPullParams{
			VMID:   config.SourceVMName,
			Tag:    sourceVMTag,
			Local:  false,
			Shrink: false,
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().RegistryPull(registryParams, registryPullParams, gomock.Any()).Return(nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		mockui := packer.MockUi{}
		mockui.Say(fmt.Sprintf("Pulling source VM %s with vanilla tag from Anka Registry", config.SourceVMName))
		mockui.Say(fmt.Sprintf("Cloning source VM %s into a new virtual machine: %s", sourceShowResponse.Name, step.vmName))

		stepAction := step.Run(ctx, state)

		assert.Equal(t, mockui.SayMessages[0].Message, "Pulling source VM source_foo with vanilla tag from Anka Registry")
		assert.Equal(t, mockui.SayMessages[1].Message, "Cloning source VM source_foo into a new virtual machine: foo")
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("shrink pulls from anka registry even when the source vm is local", func(t *testing.T) {
		sourceVMTag := "vanilla"
		config := &Config{
			Shrink:       true,
			VMName:       "foo",
			SourceVMName: "source_foo",
			SourceVMTag:  sourceVMTag,
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
		}
		registryParams := client.RegistryParams{}
		registryPullParams := client.RegistryPullParams{
			VMID:   config.SourceVMName,
			Tag:    sourceVMTag,
			Shrink: true,
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().RegistryPull(registryParams, registryPullParams, gomock.Any()).Return(nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		stepAction := step.Run(ctx, state)

		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("pull streams progress percent to ui", func(t *testing.T) {
		config := &Config{
			AlwaysFetch:  true,
			VMName:       "foo",
			SourceVMName: "source_foo",
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
		}
		registryParams := client.RegistryParams{}
		registryPullParams := client.RegistryPullParams{
			VMID:   config.SourceVMName,
			Tag:    "",
			Local:  false,
			Shrink: false,
		}

		step.vmName = config.VMName
		progressUI := &packer.MockUi{}
		state.Put("ui", progressUI)
		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().RegistryPull(registryParams, registryPullParams, gomock.Any()).
				DoAndReturn(func(registryParams client.RegistryParams, pullParams client.RegistryPullParams, outputStreamer chan string) error {
					outputStreamer <- "62%"
					outputStreamer <- "64%"
					return nil
				}).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		stepAction := step.Run(ctx, state)
		state.Put("ui", ui)

		var sayMessages []string
		for _, message := range progressUI.SayMessages {
			sayMessages = append(sayMessages, message.Message)
		}
		assert.Equal(t, multistep.ActionContinue, stepAction)
		assert.Assert(t, sliceContains(sayMessages, "62%"))
		assert.Assert(t, sliceContains(sayMessages, "64%"))
	})

	t.Run("clone vm with always fetch flag when source vm does not exist in anka registry should throw error", func(t *testing.T) {
		config := &Config{
			AlwaysFetch:  true,
			VMName:       "foo",
			SourceVMName: "source_foo",
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
		}
		sourceVMTag := ""
		registryParams := client.RegistryParams{}
		registryPullParams := client.RegistryPullParams{
			VMID:   config.SourceVMName,
			Tag:    sourceVMTag,
			Local:  false,
			Shrink: false,
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().
				RegistryPull(registryParams, registryPullParams, gomock.Any()).
				Return(fmt.Errorf("failed to pull vm %v with latest from registry (make sure to add it as the default: https://docs.veertu.com/anka/intel/command-line-reference/#registry-add)", config.SourceVMName)).
				Times(1),
			ankaUtil.EXPECT().
				StepError(ui, state, fmt.Errorf("failed to pull vm %v with latest tag from registry (make sure to add it as the default: https://docs.veertu.com/anka/intel/command-line-reference/#registry-add)", config.SourceVMName)).
				Return(multistep.ActionHalt).
				Times(1),
		)

		stepAction := step.Run(ctx, state)

		assert.Equal(t, multistep.ActionHalt, stepAction)
	})

	t.Run("clone vm and modify vm resources", func(t *testing.T) {
		err = json.Unmarshal(json.RawMessage(`{ "Name": "foo", "CPUCores": 8, "HardDrive": 40, "RAM": "8G", "UUID": "123456" }`), &clonedShowResponse)
		if err != nil {
			t.Fail()
		}

		config := &Config{
			VCPUCount:    "4",
			DiskSize:     "120G",
			RAMSize:      "16G",
			VMName:       "foo",
			SourceVMName: "source_foo",
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
		}
		stopParams := client.StopParams{
			VMName: clonedShowResponse.Name,
		}
		runParams := client.RunParams{
			VMName:  clonedShowResponse.Name,
			Command: []string{guestAPFSResizeContainerShellCommand},
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().Exists(config.SourceVMName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		// disksize
		gomock.InOrder(
			ankaUtil.EXPECT().ConvertDiskSizeToBytes(config.DiskSize).Return(uint64(120*1024*1024*1024), nil).Times(1),
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
			ankaClient.EXPECT().Modify(clonedShowResponse.Name, "set", "hard-drive", "-s", config.DiskSize).Return(nil).Times(1),
			ankaClient.EXPECT().Run(runParams).Return(0, nil).Times(1),
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
		)

		// ramsize
		gomock.InOrder(
			ankaClient.EXPECT().Modify(clonedShowResponse.Name, "set", "ram", config.RAMSize).Return(nil).Times(1),
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
		)

		// vcpucount
		gomock.InOrder(
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
			ankaClient.EXPECT().Modify(clonedShowResponse.Name, "set", "cpu", "-c", config.VCPUCount).Return(nil).Times(1),
		)

		mockui := packer.MockUi{}
		mockui.Say(fmt.Sprintf("Cloning source VM %s into a new virtual machine: %s", sourceShowResponse.Name, step.vmName))
		mockui.Say(fmt.Sprintf("Modifying VM %s disk size to %s", clonedShowResponse.Name, config.DiskSize))
		mockui.Say(fmt.Sprintf("Modifying VM %s RAM to %s", clonedShowResponse.Name, config.RAMSize))
		mockui.Say(fmt.Sprintf("Modifying VM %s VCPU core count to %v", clonedShowResponse.Name, config.VCPUCount))

		stepAction := step.Run(ctx, state)

		assert.Equal(t, mockui.SayMessages[0].Message, "Cloning source VM source_foo into a new virtual machine: foo")
		assert.Equal(t, mockui.SayMessages[1].Message, "Modifying VM foo disk size to 120G")
		assert.Equal(t, mockui.SayMessages[2].Message, "Modifying VM foo RAM to 16G")
		assert.Equal(t, mockui.SayMessages[3].Message, "Modifying VM foo VCPU core count to 4")
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("clone vm with modify vm properties", func(t *testing.T) {
		var config Config
		err = json.Unmarshal(json.RawMessage(`
			{
				"PortForwardingRules": [
					{
						"PortForwardingGuestPort": 8080,
						"PortForwardingHostPort": 80,
						"PortForwardingRuleName": "rule1"
					}
				],
				"SourceVMName": "source_foo",
				"VMName": "foo",
				"HWUUID": "abcdefgh",
				"DisplayController": "pg",
				"HostDirectoryMounts": [
					{
						"HostPath": "/tmp/packer-mount",
						"GuestFolderName": "packer-mount"
					}
				],
				"VMLabels": [
					{
						"Name": "env",
						"Value": "ci"
					}
				]
			}
		`), &config)
		if err != nil {
			t.Fail()
		}

		err = json.Unmarshal(json.RawMessage(`{  }`), &clonedDescribeResponse)
		if err != nil {
			t.Fail()
		}

		stopParams := client.StopParams{
			VMName: clonedShowResponse.Name,
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", &config)

		gomock.InOrder(
			ankaClient.EXPECT().Exists(config.SourceVMName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		// port forwarding rules
		gomock.InOrder(
			ankaClient.EXPECT().Describe(config.VMName).Return(client.DescribeResponse{}, nil).Times(1),
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
			ankaClient.EXPECT().
				Modify(clonedShowResponse.Name, "add", "port-forwarding", "--host-port", strconv.Itoa(config.PortForwardingRules[0].PortForwardingHostPort), "--guest-port", strconv.Itoa(config.PortForwardingRules[0].PortForwardingGuestPort), "rule1").
				Return(nil).
				Times(1),
		)

		// hwuuid
		gomock.InOrder(
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
			ankaClient.EXPECT().Modify(clonedShowResponse.Name, "set", "custom-variable", "hw.uuid", config.HWUUID).Return(nil).Times(1),
		)

		// display_controller
		gomock.InOrder(
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
			ankaClient.EXPECT().Modify(clonedShowResponse.Name, "set", "display", "-c", config.DisplayController).Return(nil).Times(1),
		)

		// host_directory_mounts
		gomock.InOrder(
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
			ankaClient.EXPECT().Modify(clonedShowResponse.Name, "mount", "/tmp/packer-mount:packer-mount").Return(nil).Times(1),
		)

		// vm_label
		gomock.InOrder(
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
			ankaClient.EXPECT().Modify(clonedShowResponse.Name, "label", "env", "ci").Return(nil).Times(1),
		)

		mockui := packer.MockUi{}
		mockui.Say(fmt.Sprintf("Cloning source VM %s into a new virtual machine: %s", config.SourceVMName, config.VMName))
		mockui.Say(fmt.Sprintf("Ensuring %s port-forwarding (Guest Port: %s, Host Port: %s, Rule Name: %s)", clonedShowResponse.Name, strconv.Itoa(config.PortForwardingRules[0].PortForwardingGuestPort), strconv.Itoa(config.PortForwardingRules[0].PortForwardingHostPort), config.PortForwardingRules[0].PortForwardingRuleName))
		mockui.Say(fmt.Sprintf("Modifying VM custom-variable hw.uuid to %s", config.HWUUID))
		mockui.Say(fmt.Sprintf("Modifying VM display controller to %s", config.DisplayController))
		mockui.Say(fmt.Sprintf("Ensuring %s host directory mount (Host Path: %s, Guest Folder: %s)", clonedShowResponse.Name, config.HostDirectoryMounts[0].HostPath, config.HostDirectoryMounts[0].GuestFolderName))
		mockui.Say(fmt.Sprintf("Setting label env=ci on VM %s", clonedShowResponse.Name))

		state.Put("vm_name", config.VMName)

		stepAction := step.Run(ctx, state)
		assert.Equal(t, mockui.SayMessages[0].Message, "Cloning source VM source_foo into a new virtual machine: foo")
		assert.Equal(t, mockui.SayMessages[1].Message, "Ensuring foo port-forwarding (Guest Port: 8080, Host Port: 80, Rule Name: rule1)")
		assert.Equal(t, mockui.SayMessages[2].Message, "Modifying VM custom-variable hw.uuid to abcdefgh")
		assert.Equal(t, mockui.SayMessages[3].Message, "Modifying VM display controller to pg")
		assert.Equal(t, mockui.SayMessages[4].Message, "Ensuring foo host directory mount (Host Path: /tmp/packer-mount, Guest Folder: packer-mount)")
		assert.Equal(t, mockui.SayMessages[5].Message, "Setting label env=ci on VM foo")
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("clone vm with modify vm properties with already enabled port forwarding rules should skip with error", func(t *testing.T) {
		var config Config
		err = json.Unmarshal(json.RawMessage(`
			{
				"PortForwardingRules": [
					{
						"PortForwardingGuestPort": 8080,
						"PortForwardingHostPort": 80,
						"PortForwardingRuleName": "rule1"
					}
				],
				"SourceVMName": "source_foo",
				"VMName": "foo"
			}
		`), &config)
		if err != nil {
			t.Fail()
		}

		err = json.Unmarshal(json.RawMessage(`
			{
				"network_cards": [
					{
						"port_forwarding_rules": [
							{
								"guest_port": 8080,
								"host_port": 80,
								"rule_name": "rule1"
							}
						]
					}
				]
			}
		`), &clonedDescribeResponse)
		if err != nil {
			t.Fail()
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", &config)

		gomock.InOrder(
			ankaClient.EXPECT().Exists(config.SourceVMName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
			ankaClient.EXPECT().Describe(config.VMName).Return(clonedDescribeResponse, nil).Times(1),
		)

		mockui := packer.MockUi{}
		mockui.Say(fmt.Sprintf("Cloning source VM %s into a new virtual machine: %s", config.SourceVMName, config.VMName))
		mockui.Say(fmt.Sprintf("Ensuring %s port-forwarding (Guest Port: %s, Host Port: %s, Rule Name: %s)", clonedShowResponse.Name, strconv.Itoa(config.PortForwardingRules[0].PortForwardingGuestPort), strconv.Itoa(config.PortForwardingRules[0].PortForwardingHostPort), config.PortForwardingRules[0].PortForwardingRuleName))
		mockui.Error(fmt.Sprintf("Found an existing host port rule (%s)! Skipping without setting...", strconv.Itoa(config.PortForwardingRules[0].PortForwardingHostPort)))

		state.Put("vm_name", config.VMName)

		stepAction := step.Run(ctx, state)
		assert.Equal(t, mockui.SayMessages[0].Message, "Cloning source VM source_foo into a new virtual machine: foo")
		assert.Equal(t, mockui.SayMessages[1].Message, "Ensuring foo port-forwarding (Guest Port: 8080, Host Port: 80, Rule Name: rule1)")
		assert.Equal(t, mockui.ErrorCalled, true)
		assert.Equal(t, mockui.ErrorMessage, "Found an existing host port rule (80)! Skipping without setting...")
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("[ARM] clone vm and create local tag if none exists", func(t *testing.T) {
		config := &Config{
			VMName:       "foo",
			SourceVMName: "source_foo",
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
			},
			HostArch: "arm64",
		}

		registryParams := client.RegistryParams{
			HostArch: config.HostArch,
		}
		registryPushParams := client.RegistryPushParams{
			Tag:      "local-tag-123",
			RemoteVM: "",
			Local:    true,
			Force:    false,
			VMID:     config.SourceVMName,
		}

		step.vmName = config.VMName

		state.Put("vm_name", step.vmName)
		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().Exists(config.SourceVMName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Show(config.SourceVMName).Return(sourceShowResponse, nil).Times(1),
			ankaUtil.EXPECT().RandSeq(10).Return("123").Times(1),
			ankaClient.EXPECT().RegistryPush(registryParams, registryPushParams, nil).Return(nil).Times(1),
			ankaClient.EXPECT().Clone(client.CloneParams{VMName: step.vmName, SourceUUID: sourceShowResponse.UUID}).Return(nil).Times(1),
			ankaClient.EXPECT().Show(step.vmName).Return(clonedShowResponse, nil).Times(1),
		)

		mockui := packer.MockUi{}
		mockui.Say("Preparing source VM by creating a local tag (necessary in Anka 3 to optimize disk usage of clones)")
		mockui.Say(fmt.Sprintf("Cloning source VM %s into a new virtual machine: %s", sourceShowResponse.Name, step.vmName))

		stepAction := step.Run(ctx, state)

		assert.Equal(t, mockui.SayMessages[0].Message, "Preparing source VM by creating a local tag (necessary in Anka 3 to optimize disk usage of clones)")
		assert.Equal(t, mockui.SayMessages[1].Message, "Cloning source VM source_foo into a new virtual machine: foo")
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})
}

func TestCloneVMRunWithSkipClone(t *testing.T) {
	sourceVMName := "source_foo"
	sourceVMShowResponse := client.ShowResponse{Name: sourceVMName, UUID: "1234-abcdef-hijk-5678"}

	newSkipCloneStepState := func(t *testing.T, config *Config) (*StepCloneVM, *multistep.BasicStateBag, *mocks.MockClient, *mocks.MockUtil, *packer.MockUi) {
		mockCtrl := gomock.NewController(t)
		t.Cleanup(mockCtrl.Finish)
		ankaClient := mocks.NewMockClient(mockCtrl)
		ankaUtil := mocks.NewMockUtil(mockCtrl)
		mockui := &packer.MockUi{}
		state := new(multistep.BasicStateBag)
		state.Put("ui", mockui)
		state.Put("client", ankaClient)
		state.Put("util", ankaUtil)
		state.Put("config", config)
		return &StepCloneVM{}, state, ankaClient, ankaUtil, mockui
	}

	sayMessagesOf := func(mockui *packer.MockUi) []string {
		var sayMessages []string
		for _, message := range mockui.SayMessages {
			sayMessages = append(sayMessages, message.Message)
		}
		return sayMessages
	}

	t.Run("uses source vm in place, ignores vm_name, and never clones", func(t *testing.T) {
		config := &Config{
			SkipClone:    true,
			VMName:       "ignored_vm_name",
			SourceVMName: sourceVMName,
			HostArch:     "arm64",
			PackerConfig: common.PackerConfig{PackerBuilderType: "veertu-anka-vm-clone"},
		}
		step, state, ankaClient, _, mockui := newSkipCloneStepState(t, config)

		gomock.InOrder(
			ankaClient.EXPECT().Exists(sourceVMName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Show(sourceVMName).Return(sourceVMShowResponse, nil).Times(1),
			ankaClient.EXPECT().Show(sourceVMName).Return(sourceVMShowResponse, nil).Times(1),
		)
		ankaClient.EXPECT().Clone(gomock.Any()).Times(0)
		ankaClient.EXPECT().RegistryPush(gomock.Any(), gomock.Any(), gomock.Any()).Times(0)

		stepAction := step.Run(context.Background(), state)

		assert.Equal(t, multistep.ActionContinue, stepAction)
		assert.Equal(t, state.Get("vm_name"), sourceVMName)
		sayMessages := sayMessagesOf(mockui)
		assert.Assert(t, sliceContains(sayMessages, "Skipping clone; building on source VM source_foo in place"), "got %#v", sayMessages)
		assert.Assert(t, sliceContains(sayMessages, "anka show (skip-clone): name=source_foo uuid=1234-abcdef-hijk-5678"), "got %#v", sayMessages)
	})

	t.Run("pulls source vm when missing locally", func(t *testing.T) {
		config := &Config{
			SkipClone:    true,
			SourceVMName: sourceVMName,
			PackerConfig: common.PackerConfig{PackerBuilderType: "veertu-anka-vm-clone"},
		}
		step, state, ankaClient, _, _ := newSkipCloneStepState(t, config)
		registryPullParams := client.RegistryPullParams{VMID: sourceVMName}

		gomock.InOrder(
			ankaClient.EXPECT().Exists(sourceVMName).Return(false, nil).Times(1),
			ankaClient.EXPECT().RegistryPull(client.RegistryParams{}, registryPullParams, gomock.Any()).Return(nil).Times(1),
			ankaClient.EXPECT().Show(sourceVMName).Return(sourceVMShowResponse, nil).Times(2),
		)
		ankaClient.EXPECT().Clone(gomock.Any()).Times(0)

		assert.Equal(t, multistep.ActionContinue, step.Run(context.Background(), state))
	})

	t.Run("always_fetch pulls source vm", func(t *testing.T) {
		config := &Config{
			SkipClone:    true,
			AlwaysFetch:  true,
			SourceVMName: sourceVMName,
			PackerConfig: common.PackerConfig{PackerBuilderType: "veertu-anka-vm-clone"},
		}
		step, state, ankaClient, _, _ := newSkipCloneStepState(t, config)
		registryPullParams := client.RegistryPullParams{VMID: sourceVMName}

		gomock.InOrder(
			ankaClient.EXPECT().RegistryPull(client.RegistryParams{}, registryPullParams, gomock.Any()).Return(nil).Times(1),
			ankaClient.EXPECT().Show(sourceVMName).Return(sourceVMShowResponse, nil).Times(2),
		)
		ankaClient.EXPECT().Clone(gomock.Any()).Times(0)

		assert.Equal(t, multistep.ActionContinue, step.Run(context.Background(), state))
	})

	t.Run("modifies source vm resources in place", func(t *testing.T) {
		config := &Config{
			SkipClone:    true,
			RAMSize:      "16G",
			VCPUCount:    "4",
			SourceVMName: sourceVMName,
			PackerConfig: common.PackerConfig{PackerBuilderType: "veertu-anka-vm-clone"},
		}
		step, state, ankaClient, _, mockui := newSkipCloneStepState(t, config)
		sourceVMShowWithResources := client.ShowResponse{Name: sourceVMName, UUID: sourceVMShowResponse.UUID, VCPUCores: 8, RAM: "8G"}
		stopParams := client.StopParams{VMName: sourceVMName}

		gomock.InOrder(
			ankaClient.EXPECT().Exists(sourceVMName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Show(sourceVMName).Return(sourceVMShowWithResources, nil).Times(2),
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
			ankaClient.EXPECT().Modify(sourceVMName, "set", "ram", config.RAMSize).Return(nil).Times(1),
			ankaClient.EXPECT().Stop(stopParams).Return(nil).Times(1),
			ankaClient.EXPECT().Modify(sourceVMName, "set", "cpu", "-c", config.VCPUCount).Return(nil).Times(1),
		)
		ankaClient.EXPECT().Clone(gomock.Any()).Times(0)

		stepAction := step.Run(context.Background(), state)

		assert.Equal(t, multistep.ActionContinue, stepAction)
		sayMessages := sayMessagesOf(mockui)
		assert.Assert(t, sliceContains(sayMessages, "Modifying VM source_foo RAM to 16G"), "got %#v", sayMessages)
		assert.Assert(t, sliceContains(sayMessages, "Modifying VM source_foo VCPU core count to 4"), "got %#v", sayMessages)
	})

	t.Run("packer force does not delete source vm", func(t *testing.T) {
		config := &Config{
			SkipClone:    true,
			SourceVMName: sourceVMName,
			PackerConfig: common.PackerConfig{
				PackerBuilderType: "veertu-anka-vm-clone",
				PackerForce:       true,
			},
		}
		step, state, ankaClient, _, _ := newSkipCloneStepState(t, config)

		gomock.InOrder(
			ankaClient.EXPECT().Exists(sourceVMName).Return(true, nil).Times(1),
			ankaClient.EXPECT().Show(sourceVMName).Return(sourceVMShowResponse, nil).Times(2),
		)
		ankaClient.EXPECT().Delete(gomock.Any()).Times(0)

		assert.Equal(t, multistep.ActionContinue, step.Run(context.Background(), state))
	})

	t.Run("cleanup after failed build does not delete source vm", func(t *testing.T) {
		config := &Config{
			SkipClone:    true,
			SourceVMName: sourceVMName,
			PackerConfig: common.PackerConfig{PackerBuilderType: "veertu-anka-vm-clone"},
		}
		step, state, ankaClient, _, _ := newSkipCloneStepState(t, config)
		step.client = ankaClient
		step.vmName = sourceVMName
		state.Put(multistep.StateHalted, true)
		ankaClient.EXPECT().Delete(gomock.Any()).Times(0)

		step.Cleanup(state)
	})
}

func TestCloneVMCleanupDeletesClonedVMAfterFailedBuild(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	defer mockCtrl.Finish()
	ankaClient := mocks.NewMockClient(mockCtrl)
	state := new(multistep.BasicStateBag)
	state.Put("ui", &packer.MockUi{})
	state.Put("config", &Config{VMName: "foo", SourceVMName: "source_foo"})
	state.Put(multistep.StateHalted, true)
	step := StepCloneVM{client: ankaClient, vmName: "foo"}

	ankaClient.EXPECT().Delete(client.DeleteParams{VMName: "foo"}).Return(nil).Times(1)

	step.Cleanup(state)
}

func sliceContains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
