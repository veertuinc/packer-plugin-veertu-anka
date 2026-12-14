package anka

import (
	"context"
	"errors"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/veertuinc/packer-plugin-veertu-anka/client"
	mocks "github.com/veertuinc/packer-plugin-veertu-anka/mocks"
	"gotest.tools/v3/assert"
)

func testConfig() map[string]interface{} {
	return map[string]interface{}{
		"type":      "veertu-anka-create-vm",
		"installer": "/Applications/Install macOS Big Sur.app",
		"disk_size": 80,
		"vm_name":   "test-prepare-anka-create",
	}
}

func boolPtr(value bool) *bool {
	return &value
}

func TestBuilderPrepare(t *testing.T) {
	var b Builder

	c := testConfig()

	if _, _, err := b.Prepare(c); err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}
}

func TestConfigShouldStopVM(t *testing.T) {
	t.Run("defaults to false when unset and no thin_oci_pulls", func(t *testing.T) {
		cfg := &Config{}
		assert.Equal(t, false, cfg.shouldStopVM())
	})

	t.Run("defaults to true when unset and thin_oci_pulls is configured", func(t *testing.T) {
		cfg := &Config{
			ThinOCIPulls: []ThinOCIPull{{URL: "oci://ghcr.io/homebrew/core/cmake:4.3.4"}},
		}
		assert.Equal(t, true, cfg.shouldStopVM())
	})

	t.Run("respects explicit stop_vm false even with thin_oci_pulls", func(t *testing.T) {
		cfg := &Config{
			StopVM:       boolPtr(false),
			ThinOCIPulls: []ThinOCIPull{{URL: "oci://ghcr.io/homebrew/core/cmake:4.3.4"}},
		}
		assert.Equal(t, false, cfg.shouldStopVM())
	})

	t.Run("respects explicit stop_vm true without thin_oci_pulls", func(t *testing.T) {
		cfg := &Config{
			StopVM: boolPtr(true),
		}
		assert.Equal(t, true, cfg.shouldStopVM())
	})
}

func TestBuilderFinalizeVM(t *testing.T) {
	ctx := context.Background()
	ui := packer.TestUi(t)
	expectedDescribe := client.DescribeResponse{
		UUID: "vm-uuid-1",
		Name: "test-vm",
	}
	enterpriseLicense := client.LicenseResponse{
		LicenseType: "com.veertu.anka.enterprise",
	}
	expectedSyncParams := client.RunParams{
		VMName:  "test-vm",
		Command: []string{"/bin/sync"},
	}

	t.Run("syncs running VM then suspends by default without thin_oci_pulls", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		defer mockCtrl.Finish()
		ankaClient := mocks.NewMockClient(mockCtrl)

		b := &Builder{config: &Config{}}
		gomock.InOrder(
			ankaClient.EXPECT().Show("test-vm").Return(client.ShowResponse{Name: "test-vm", Status: "running"}, nil).Times(1),
			ankaClient.EXPECT().RunContext(gomock.Any(), expectedSyncParams).Return(0, nil).Times(1),
			ankaClient.EXPECT().Describe("test-vm").Return(expectedDescribe, nil).Times(1),
			ankaClient.EXPECT().License().Return(enterpriseLicense, nil).Times(1),
			ankaClient.EXPECT().Suspend(client.SuspendParams{VMName: "test-vm"}).Return(nil).Times(1),
		)

		descr, err := b.finalizeVM(ctx, ui, ankaClient, "test-vm")
		assert.NilError(t, err)
		assert.Equal(t, expectedDescribe.UUID, descr.UUID)
	})

	t.Run("syncs running VM then stops by default when thin_oci_pulls is configured", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		defer mockCtrl.Finish()
		ankaClient := mocks.NewMockClient(mockCtrl)

		b := &Builder{
			config: &Config{
				ThinOCIPulls: []ThinOCIPull{{URL: "oci://ghcr.io/homebrew/core/cmake:4.3.4"}},
			},
		}
		gomock.InOrder(
			ankaClient.EXPECT().Show("test-vm").Return(client.ShowResponse{Name: "test-vm", Status: "running"}, nil).Times(1),
			ankaClient.EXPECT().RunContext(gomock.Any(), expectedSyncParams).Return(0, nil).Times(1),
			ankaClient.EXPECT().Describe("test-vm").Return(expectedDescribe, nil).Times(1),
			ankaClient.EXPECT().License().Return(enterpriseLicense, nil).Times(1),
			ankaClient.EXPECT().Stop(client.StopParams{VMName: "test-vm"}).Return(nil).Times(1),
		)

		descr, err := b.finalizeVM(ctx, ui, ankaClient, "test-vm")
		assert.NilError(t, err)
		assert.Equal(t, expectedDescribe.UUID, descr.UUID)
	})

	t.Run("respects explicit stop_vm false with thin_oci_pulls", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		defer mockCtrl.Finish()
		ankaClient := mocks.NewMockClient(mockCtrl)

		b := &Builder{
			config: &Config{
				StopVM:       boolPtr(false),
				ThinOCIPulls: []ThinOCIPull{{URL: "oci://ghcr.io/homebrew/core/cmake:4.3.4"}},
			},
		}
		gomock.InOrder(
			ankaClient.EXPECT().Show("test-vm").Return(client.ShowResponse{Name: "test-vm", Status: "running"}, nil).Times(1),
			ankaClient.EXPECT().RunContext(gomock.Any(), expectedSyncParams).Return(0, nil).Times(1),
			ankaClient.EXPECT().Describe("test-vm").Return(expectedDescribe, nil).Times(1),
			ankaClient.EXPECT().License().Return(enterpriseLicense, nil).Times(1),
			ankaClient.EXPECT().Suspend(client.SuspendParams{VMName: "test-vm"}).Return(nil).Times(1),
		)

		_, err := b.finalizeVM(ctx, ui, ankaClient, "test-vm")
		assert.NilError(t, err)
	})

	t.Run("developer license forces stop even when stop_vm is false", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		defer mockCtrl.Finish()
		ankaClient := mocks.NewMockClient(mockCtrl)

		b := &Builder{
			config: &Config{
				StopVM: boolPtr(false),
			},
		}
		gomock.InOrder(
			ankaClient.EXPECT().Show("test-vm").Return(client.ShowResponse{Name: "test-vm", Status: "running"}, nil).Times(1),
			ankaClient.EXPECT().RunContext(gomock.Any(), expectedSyncParams).Return(0, nil).Times(1),
			ankaClient.EXPECT().Describe("test-vm").Return(expectedDescribe, nil).Times(1),
			ankaClient.EXPECT().License().Return(client.LicenseResponse{LicenseType: "com.veertu.anka.develop"}, nil).Times(1),
			ankaClient.EXPECT().Stop(client.StopParams{VMName: "test-vm"}).Return(nil).Times(1),
		)

		_, err := b.finalizeVM(ctx, ui, ankaClient, "test-vm")
		assert.NilError(t, err)
	})

	t.Run("skips guest sync when VM is already stopped", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		defer mockCtrl.Finish()
		ankaClient := mocks.NewMockClient(mockCtrl)

		b := &Builder{config: &Config{StopVM: boolPtr(true)}}
		gomock.InOrder(
			ankaClient.EXPECT().Show("test-vm").Return(client.ShowResponse{Name: "test-vm", Status: "stopped"}, nil).Times(1),
			ankaClient.EXPECT().Describe("test-vm").Return(expectedDescribe, nil).Times(1),
			ankaClient.EXPECT().License().Return(enterpriseLicense, nil).Times(1),
			ankaClient.EXPECT().Stop(client.StopParams{VMName: "test-vm"}).Return(nil).Times(1),
		)

		_, err := b.finalizeVM(ctx, ui, ankaClient, "test-vm")
		assert.NilError(t, err)
	})

	t.Run("continues to stop/suspend when guest sync fails", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		defer mockCtrl.Finish()
		ankaClient := mocks.NewMockClient(mockCtrl)

		b := &Builder{config: &Config{}}
		gomock.InOrder(
			ankaClient.EXPECT().Show("test-vm").Return(client.ShowResponse{Name: "test-vm", Status: "running"}, nil).Times(1),
			ankaClient.EXPECT().RunContext(gomock.Any(), expectedSyncParams).Return(1, errors.New("guest already shutting down")).Times(1),
			ankaClient.EXPECT().Describe("test-vm").Return(expectedDescribe, nil).Times(1),
			ankaClient.EXPECT().License().Return(enterpriseLicense, nil).Times(1),
			ankaClient.EXPECT().Suspend(client.SuspendParams{VMName: "test-vm"}).Return(nil).Times(1),
		)

		_, err := b.finalizeVM(ctx, ui, ankaClient, "test-vm")
		assert.NilError(t, err)
	})
}
