package anka

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/veertuinc/packer-plugin-veertu-anka/client"
	mocks "github.com/veertuinc/packer-plugin-veertu-anka/mocks"
	"gotest.tools/v3/assert"
)

func TestStartVMRun(t *testing.T) {
	mockCtrl := gomock.NewController(t)
	defer mockCtrl.Finish()
	ankaClient := mocks.NewMockClient(mockCtrl)
	ankaUtil := mocks.NewMockUtil(mockCtrl)

	step := StepStartVM{}
	ui := packer.TestUi(t)
	ctx := context.Background()
	state := new(multistep.BasicStateBag)

	state.Put("ui", ui)
	state.Put("client", ankaClient)
	state.Put("util", ankaUtil)
	state.Put("vm_name", "foo")

	t.Run("start vm", func(t *testing.T) {
		config := &Config{}

		state.Put("config", config)

		waitNetParams := client.RunParams{
			VMName:  "foo",
			Command: guestNetworkReadinessShCommand(),
		}

		gomock.InOrder(
			ankaClient.EXPECT().Start(client.StartParams{VMName: "foo"}).Return(nil).Times(1),
			ankaClient.EXPECT().RunContext(ctx, waitNetParams).Return(0, nil).Times(1),
		)

		stepAction := step.Run(ctx, state)
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("start vm with boot delay", func(t *testing.T) {
		config := &Config{
			BootDelay: "1s",
		}

		mockui := packer.MockUi{}
		mockui.Say(fmt.Sprintf("Waiting for %s for clone to boot", config.BootDelay))

		state.Put("config", config)

		waitNetParams := client.RunParams{
			VMName:  "foo",
			Command: guestNetworkReadinessShCommand(),
		}

		gomock.InOrder(
			ankaClient.EXPECT().Start(client.StartParams{VMName: "foo"}).Return(nil).Times(1),
			ankaClient.EXPECT().RunContext(ctx, waitNetParams).Return(0, nil).Times(1),
		)

		stepAction := step.Run(ctx, state)
		assert.Equal(t, mockui.SayMessages[0].Message, "Waiting for 1s for clone to boot")
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})

	t.Run("start vm but fail to start", func(t *testing.T) {
		config := &Config{}

		state.Put("config", config)

		gomock.InOrder(
			ankaClient.EXPECT().Start(client.StartParams{VMName: "foo"}).Return(fmt.Errorf("failed to start vm %s", "foo")).Times(1),
			ankaUtil.EXPECT().StepError(ui, state, fmt.Errorf("failed to start vm %s", "foo")).Return(multistep.ActionHalt).Times(1),
		)

		stepAction := step.Run(ctx, state)
		assert.Equal(t, multistep.ActionHalt, stepAction)
	})

	t.Run("start vm with wait_for_networking false skips wait-network run", func(t *testing.T) {
		waitNetDisabled := false
		config := &Config{
			WaitForNetworking: &waitNetDisabled,
		}

		state.Put("config", config)

		ankaClient.EXPECT().Start(client.StartParams{VMName: "foo"}).Return(nil).Times(1)

		stepAction := step.Run(ctx, state)
		assert.Equal(t, multistep.ActionContinue, stepAction)
	})
}

type startStubAnkaClient struct {
	*client.AnkaClient
}

func (c *startStubAnkaClient) Start(_ client.StartParams) error {
	return nil
}

func waitForPIDFile(t *testing.T, pidFilePath string, timeout time.Duration) int {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		rawPID, err := os.ReadFile(pidFilePath)
		if err == nil {
			trimmedPID := strings.TrimSpace(string(rawPID))
			if trimmedPID != "" {
				parsedPID, parseErr := strconv.Atoi(trimmedPID)
				assert.NilError(t, parseErr)
				return parsedPID
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for fake anka PID file %s", pidFilePath)
	return 0
}

func TestStartVMRunInterruptible(t *testing.T) {
	t.Run("cancelling context interrupts guest network ping wait", func(t *testing.T) {
		fakeBinDir := t.TempDir()
		pidFilePath := filepath.Join(fakeBinDir, "fake-anka.pid")
		fakeAnkaScript := fmt.Sprintf("#!/bin/sh\necho $$ > %q\nexec /bin/sleep 30\n", pidFilePath)
		fakeAnkaPath := filepath.Join(fakeBinDir, "anka")
		assert.NilError(t, os.WriteFile(fakeAnkaPath, []byte(fakeAnkaScript), 0755))
		t.Setenv("PATH", fakeBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		mockCtrl := gomock.NewController(t)
		defer mockCtrl.Finish()
		ankaUtil := mocks.NewMockUtil(mockCtrl)

		state := new(multistep.BasicStateBag)
		state.Put("ui", packer.TestUi(t))
		state.Put("client", &startStubAnkaClient{AnkaClient: &client.AnkaClient{}})
		state.Put("util", ankaUtil)
		state.Put("vm_name", "foo")
		state.Put("config", &Config{})

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		stepActionCh := make(chan multistep.StepAction, 1)
		go func() {
			step := StepStartVM{}
			stepActionCh <- step.Run(ctx, state)
		}()

		fakeAnkaPID := waitForPIDFile(t, pidFilePath, 2*time.Second)
		t.Cleanup(func() {
			_ = syscall.Kill(fakeAnkaPID, syscall.SIGKILL)
		})

		cancel()

		select {
		case stepAction := <-stepActionCh:
			assert.Equal(t, multistep.ActionHalt, stepAction)
			_, hasError := state.GetOk("error")
			assert.Assert(t, !hasError, "cancelled step must not record a build error")
		case <-time.After(2 * time.Second):
			t.Fatal("StepStartVM.Run did not return after context cancellation during guest network wait")
		}
	})

	t.Run("cancelling context interrupts boot delay before guest network wait", func(t *testing.T) {
		mockCtrl := gomock.NewController(t)
		defer mockCtrl.Finish()
		ankaClient := mocks.NewMockClient(mockCtrl)
		ankaUtil := mocks.NewMockUtil(mockCtrl)

		ankaClient.EXPECT().Start(client.StartParams{VMName: "foo"}).Return(nil).Times(1)

		state := new(multistep.BasicStateBag)
		state.Put("ui", packer.TestUi(t))
		state.Put("client", ankaClient)
		state.Put("util", ankaUtil)
		state.Put("vm_name", "foo")
		state.Put("config", &Config{BootDelay: "3s"})

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		stepActionCh := make(chan multistep.StepAction, 1)
		go func() {
			step := StepStartVM{}
			stepActionCh <- step.Run(ctx, state)
		}()

		time.Sleep(50 * time.Millisecond)
		cancel()

		select {
		case stepAction := <-stepActionCh:
			assert.Equal(t, multistep.ActionHalt, stepAction)
			_, hasError := state.GetOk("error")
			assert.Assert(t, !hasError, "cancelled step must not record a build error")
		case <-time.After(1 * time.Second):
			t.Fatal("StepStartVM.Run did not return after context cancellation during boot_delay")
		}
	})
}
