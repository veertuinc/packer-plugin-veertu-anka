package anka

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/veertuinc/packer-plugin-veertu-anka/client"
	"github.com/veertuinc/packer-plugin-veertu-anka/util"
)

// StepStartVM will start the created/cloned vms
type StepStartVM struct{}

func sleepWithContext(ctx context.Context, delay time.Duration) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if delay <= 0 {
		return nil
	}

	delayTimer := time.NewTimer(delay)
	defer delayTimer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-delayTimer.C:
		return nil
	}
}

// Run will call the necessary client commands to start the vm
func (s *StepStartVM) Run(ctx context.Context, state multistep.StateBag) multistep.StepAction {
	config := state.Get("config").(*Config)
	ui := state.Get("ui").(packer.Ui)
	util := state.Get("util").(util.Util)
	onError := func(err error) multistep.StepAction {
		return util.StepError(ui, state, err)
	}
	cmdClient := state.Get("client").(client.Client)
	vmName := state.Get("vm_name").(string)

	err := cmdClient.Start(client.StartParams{
		VMName: vmName,
	})
	if err != nil {
		return onError(err)
	}

	if config.BootDelay != "" {
		bootDelayDuration, err := time.ParseDuration(config.BootDelay)
		if err != nil {
			return onError(err)
		}

		if ctx.Err() != nil {
			return multistep.ActionHalt
		}

		ui.Say(fmt.Sprintf("Waiting for %s for clone to boot", bootDelayDuration))
		if err := sleepWithContext(ctx, bootDelayDuration); err != nil {
			return multistep.ActionHalt
		}
	}

	if config.shouldWaitForGuestNetworking() {
		if ctx.Err() != nil {
			return multistep.ActionHalt
		}

		ui.Say("Waiting for guest network (ping reachability check)...")
		_, err = cmdClient.RunContext(ctx, client.RunParams{
			VMName:  vmName,
			Command: guestNetworkReadinessShCommand(),
		})
		if err != nil {
			if ctx.Err() != nil {
				return multistep.ActionHalt
			}
			return onError(err)
		}
	}

	return multistep.ActionContinue
}

// Cleanup will run when errors occur
// Nothing to do here since this just this step just starts vms
func (s *StepStartVM) Cleanup(state multistep.StateBag) {
}
