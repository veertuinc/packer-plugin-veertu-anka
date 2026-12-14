//go:generate packer-sdc mapstructure-to-hcl2 -type Config,PortForwardingRule,HostDirectoryMount,VMLabel,ThinOCIPull

package anka

import (
	"errors"
	"os"
	"runtime"
	"strings"

	"github.com/hashicorp/packer-plugin-sdk/common"
	"github.com/hashicorp/packer-plugin-sdk/communicator"
	"github.com/hashicorp/packer-plugin-sdk/packer"
	"github.com/hashicorp/packer-plugin-sdk/template/config"
	"github.com/hashicorp/packer-plugin-sdk/template/interpolate"
	"github.com/mitchellh/mapstructure"
	"github.com/veertuinc/packer-plugin-veertu-anka/client"
	"github.com/veertuinc/packer-plugin-veertu-anka/util"
)

const defaultBootDelay = "7s"

// PortForwardingRule defines the requirements for port forwarding
type PortForwardingRule struct {
	PortForwardingGuestPort int    `mapstructure:"port_forwarding_guest_port"`
	PortForwardingHostPort  int    `mapstructure:"port_forwarding_host_port"`
	PortForwardingRuleName  string `mapstructure:"port_forwarding_rule_name"`
}

// Config initializes the builders using mapstructure which decodes
// generic map values from either the json or hcl2 config files provided
type Config struct {
	common.PackerConfig `mapstructure:",squash"`
	Comm                communicator.Config `mapstructure:",squash"`

	AnkaLogLevel string `mapstructure:"log_level"`
	AnkaUser     string `mapstructure:"anka_user"`
	AnkaPassword string `mapstructure:"anka_password"`

	Installer    string `mapstructure:"installer"`
	SourceVMName string `mapstructure:"source_vm_name"`
	SourceVMTag  string `mapstructure:"source_vm_tag"`

	VMName    string `mapstructure:"vm_name"`
	DiskSize  string `mapstructure:"disk_size"`
	RAMSize   string `mapstructure:"ram_size"`
	VCPUCount string `mapstructure:"vcpu_count"`

	AlwaysFetch bool `mapstructure:"always_fetch"`

	// Shrink pulls the source VM with --shrink, which deletes other local tags so the same thin tag can be applied again.
	// When true, the builder pulls even if the source VM is already local.
	Shrink bool `mapstructure:"shrink"`

	// SkipClone builds on source_vm_name in place instead of cloning it; vm_name is ignored.
	SkipClone bool `mapstructure:"skip_clone"`

	ThinOCIPulls []ThinOCIPull `mapstructure:"thin_oci_pulls"`

	UpdateAddons bool `mapstructure:"update_addons"`

	Remote       string `mapstructure:"remote"`
	NodeCertPath string `mapstructure:"cert"`
	NodeKeyPath  string `mapstructure:"key"`
	CaRootPath   string `mapstructure:"cacert"`
	IsInsecure   bool   `mapstructure:"insecure"`

	PortForwardingRules []PortForwardingRule `mapstructure:"port_forwarding_rules"`
	HostDirectoryMounts []HostDirectoryMount `mapstructure:"host_directory_mounts"`
	VMLabels            []VMLabel            `mapstructure:"vm_label"`

	HWUUID            string `mapstructure:"hw_uuid,omitempty"`
	BootDelay         string `mapstructure:"boot_delay"`
	// WaitForNetworking runs a ping-based reachability check in the guest after start (and after boot_delay).
	// Nil/unset defaults to true; set to false to skip.
	WaitForNetworking *bool `mapstructure:"wait_for_networking"`
	UseAnkaCP         bool `mapstructure:"use_anka_cp"`
	DisplayController string `mapstructure:"display_controller,omitempty"`

	StopVM *bool `mapstructure:"stop_vm"`

	HostArch string `mapstructure:"host_arch,omitempty"`

	ctx interpolate.Context //nolint:structcheck
}

// NewConfig generates a machine readable config from the generic map values above
// and provides an inital setup values and scrubs the data for any mistakes
func NewConfig(raws ...interface{}) (*Config, error) {
	var c Config
	util := util.AnkaUtil{}

	var md mapstructure.Metadata
	err := config.Decode(&c, &config.DecodeOpts{
		Metadata:    &md,
		Interpolate: true,
	}, raws...)
	if err != nil {
		return nil, err
	}

	if c.BootDelay == "" {
		c.BootDelay = defaultBootDelay
	}

	if c.AnkaPassword != "" {
		os.Setenv("ANKA_DEFAULT_PASSWD", c.AnkaPassword)
	}

	if c.AnkaUser != "" {
		os.Setenv("ANKA_DEFAULT_USER", c.AnkaUser)
	}

	if c.AnkaLogLevel == "debug" { // allow debug logging for anka; useful for 3.1 click script troubleshooting
		os.Setenv("ANKA_LOG_LEVEL", "debug")
	}

	var errs *packer.MultiError

	if c.Comm.Type == "" {
		c.Comm.Type = "anka"
	}

	c.HostArch = runtime.GOARCH

	if c.Installer == "" && c.SourceVMName == "" {
		errs = packer.MultiErrorAppend(errs, errors.New("installer or source_vm_name must be specified"))
	}

	if c.Installer != "" && c.SourceVMName != "" {
		errs = packer.MultiErrorAppend(errs, errors.New("cannot specify both an installer and source_vm_name"))
	}

	if c.SourceVMName != "" && strings.ContainsAny(c.SourceVMName, " \n") {
		errs = packer.MultiErrorAppend(errs, errors.New("source_vm_name name contains spaces"))
	}

	if len(c.PortForwardingRules) > 0 {
		for index, rule := range c.PortForwardingRules {
			if rule.PortForwardingGuestPort == 0 {
				errs = packer.MultiErrorAppend(errs, errors.New("guest port is required"))
			}
			if rule.PortForwardingRuleName == "" {
				c.PortForwardingRules[index].PortForwardingRuleName = util.RandSeq(10)
			}
		}
	}

	if len(c.HostDirectoryMounts) > 0 {
		for _, hostDirectoryMount := range c.HostDirectoryMounts {
			if hostDirectoryMount.HostPath == "" {
				errs = packer.MultiErrorAppend(errs, errors.New("host_path is required for host_directory_mounts"))
			}
		}
	}

	if len(c.VMLabels) > 0 {
		if err := validateVMLabels(c.VMLabels); err != nil {
			errs = packer.MultiErrorAppend(errs, err)
		}
	}

	if len(c.ThinOCIPulls) > 0 {
		if c.SourceVMName == "" {
			errs = packer.MultiErrorAppend(errs, errors.New("thin_oci_pulls requires source_vm_name"))
		}
		if err := validateThinOCIPulls(c.ThinOCIPulls); err != nil {
			errs = packer.MultiErrorAppend(errs, err)
		}
	}

	if err := client.ValidateOCIRemoteTLSOptions(c.registryParams()); err != nil {
		errs = packer.MultiErrorAppend(errs, err)
	}

	if errs != nil && len(errs.Errors) > 0 {
		return nil, errs
	}

	return &c, nil
}

func (c *Config) registryParams() client.RegistryParams {
	return client.RegistryParams{
		Remote:       c.Remote,
		NodeCertPath: c.NodeCertPath,
		NodeKeyPath:  c.NodeKeyPath,
		CaRootPath:   c.CaRootPath,
		IsInsecure:   c.IsInsecure,
		HostArch:     c.HostArch,
	}
}

func (c *Config) shouldWaitForGuestNetworking() bool {
	if c.WaitForNetworking == nil {
		return true
	}
	return *c.WaitForNetworking
}

func (c *Config) shouldStopVM() bool {
	if c.StopVM != nil {
		return *c.StopVM
	}
	return len(c.ThinOCIPulls) > 0
}
