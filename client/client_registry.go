package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"net/http"

	"github.com/hashicorp/packer-plugin-sdk/net"
)

// Run command against the registry
type RegistryParams struct {
	Remote       string
	NodeCertPath string
	NodeKeyPath  string
	CaRootPath   string
	IsInsecure   bool
	HostArch     string
}

// https://docs.veertu.com/anka/intel/command-line-reference/#registry-list
type RegistryListResponse struct {
	Latest string `json:"latest"`
	ID     string `json:"id"`
	Name   string `json:"name"`
}

func (c *AnkaClient) RegistryList(registryParams RegistryParams) ([]RegistryListResponse, error) {
	var response []RegistryListResponse

	output, err := runRegistryCommand(registryParams, "list")
	if err != nil {
		return nil, err
	}
	if output.Status != "OK" {
		log.Print("Error executing registry list command: ", output.ExceptionType, " ", output.Message)
		return nil, errors.New(output.Message)
	}

	err = json.Unmarshal(output.Body, &response)
	if err != nil {
		return response, err
	}

	return response, nil
}

type RegistryRemote struct {
	Default bool   `json:"default"`
	Url     string `json:"url"`
	Name    string `json:"name"`
}

func (c *AnkaClient) RegistryListRepos() ([]RegistryRemote, error) {
	var response []RegistryRemote

	output, err := runRegistryCommand(RegistryParams{}, "list-repos")
	if err != nil {
		return response, err
	}
	if output.Status != "OK" {
		log.Print("Error executing 'registry list-repos' command: ", output.ExceptionType, " ", output.Message)
		return response, errors.New(output.Message)
	}
	err = json.Unmarshal(output.Body, &response)
	if err != nil {
		return response, err
	}

	return response, nil
}

type RegistryPullParams struct {
	VMID   string
	Tag    string
	Local  bool
	Shrink bool
}

func registryPullCommandArgs(pullParams RegistryPullParams) []string {
	cmdArgs := []string{"pull"}
	if pullParams.Tag != "" {
		cmdArgs = append(cmdArgs, "--tag", pullParams.Tag)
	}
	if pullParams.Local {
		cmdArgs = append(cmdArgs, "--local")
	}
	if pullParams.Shrink {
		cmdArgs = append(cmdArgs, "--shrink")
	}
	return append(cmdArgs, pullParams.VMID)
}

func (c *AnkaClient) RegistryPull(registryParams RegistryParams, pullParams RegistryPullParams, outputStreamer chan string) error {
	output, err := runRegistryCommandWithProgress(registryParams, outputStreamer, registryPullCommandArgs(pullParams)...)
	if err != nil {
		return err
	}
	if output.Status != "OK" {
		return errors.New(output.Message)
	}

	return nil
}

// https://docs.veertu.com/anka/intel/command-line-reference/#registry-push
type RegistryPushParams struct {
	VMID        string
	Tag         string
	Description string
	RemoteVM    string
	Local       bool
	Force       bool
}

func (c *AnkaClient) RegistryPush(registryParams RegistryParams, pushParams RegistryPushParams, outputStreamer chan string) error {
	cmdArgs := []string{"push"}

	if pushParams.Tag != "" {
		cmdArgs = append(cmdArgs, "--tag", pushParams.Tag)
	}

	if pushParams.Description != "" {
		cmdArgs = append(cmdArgs, "--description", pushParams.Description) // quotes aren't needed
	}

	if pushParams.RemoteVM != "" {
		cmdArgs = append(cmdArgs, "--remote-vm", pushParams.RemoteVM)
	}

	if pushParams.Local {
		cmdArgs = append(cmdArgs, "--local")
	}

	if pushParams.Force {
		cmdArgs = append(cmdArgs, "--force")
	}

	cmdArgs = append(cmdArgs, pushParams.VMID)

	output, err := runRegistryCommandWithProgress(registryParams, outputStreamer, cmdArgs...)
	if err != nil {
		return err
	}
	if output.Status != "OK" {
		return errors.New(output.Message)
	}

	return nil
}

// https://docs.veertu.com/anka/anka-build-cloud/working-with-registry-and-api/#revert
func (c *AnkaClient) RegistryRevert(url string, id string) error {
	response, err := registryRESTRequest("DELETE", fmt.Sprintf("%s/registry/revert?id=%s", url, id), nil)
	if err != nil {
		return err
	}
	if response.Status != statusOK {
		return fmt.Errorf("failed to revert VM on registry: %s", response.Message)
	}

	return nil
}

func registryRESTRequest(method string, url string, body io.Reader) (MachineReadableOutput, error) {
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		return MachineReadableOutput{}, err
	}

	httpClient := net.HttpClientWithEnvironmentProxy()

	resp, err := httpClient.Do(request)
	if err != nil {
		return MachineReadableOutput{}, err
	}

	if resp.StatusCode == 200 {
		defer resp.Body.Close()

		body, err := ioutil.ReadAll(resp.Body)
		if err != nil {
			return MachineReadableOutput{}, err
		}

		return parseOutput(body)
	}

	return MachineReadableOutput{}, fmt.Errorf("unsupported http response code: %d", resp.StatusCode)
}
