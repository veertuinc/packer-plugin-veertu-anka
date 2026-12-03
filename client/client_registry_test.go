package client

import (
	"testing"

	"gotest.tools/v3/assert"
)

func TestRegistryPullCommandArgs(t *testing.T) {
	t.Run("pull with a tag", func(t *testing.T) {
		assert.DeepEqual(t,
			[]string{"pull", "--tag", "vanilla", "macos-base"},
			registryPullCommandArgs(RegistryPullParams{VMID: "macos-base", Tag: "vanilla"}),
		)
	})

	t.Run("shrink without local deletes other local tags", func(t *testing.T) {
		assert.DeepEqual(t,
			[]string{"pull", "--tag", "vanilla", "--shrink", "macos-base"},
			registryPullCommandArgs(RegistryPullParams{VMID: "macos-base", Tag: "vanilla", Shrink: true}),
		)
	})

	t.Run("local checkout can also shrink", func(t *testing.T) {
		assert.DeepEqual(t,
			[]string{"pull", "--local", "--shrink", "macos-base"},
			registryPullCommandArgs(RegistryPullParams{VMID: "macos-base", Local: true, Shrink: true}),
		)
	})
}
