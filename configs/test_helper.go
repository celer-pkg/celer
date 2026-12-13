package configs

import (
	"path/filepath"

	"github.com/celer-pkg/celer/context"
)

type fakeContext struct {
	context.Context
	buildType string
	ports     []string
	platform  context.Platform
}

func (f fakeContext) BuildType() string { return f.buildType }
func (f fakeContext) Platform() context.Platform {
	if f.platform != nil {
		return f.platform
	}
	return fakePlatform{}
}
func (f fakeContext) Project() context.Project { return fakeProject{ports: f.ports} }
func (f fakeContext) LibraryFolder() string {
	return filepath.Join(fakePlatform{}.GetName(), fakeProject{}.GetName(), f.buildType)
}
func (f fakeContext) ExprVars() *context.ExprVars { return nil }

type fakePlatform struct {
	context.Platform
	toolchain context.Toolchain
}

func (fakePlatform) GetName() string                   { return "test-platform" }
func (fakePlatform) GetHostName() string               { return "test-host" }
func (f fakePlatform) GetToolchain() context.Toolchain { return f.toolchain }

type fakeToolchain struct {
	context.Toolchain
	name            string
	version         string
	systemName      string
	systemProcessor string
	cStandard       string
	cxxStandard     string
}

func (f fakeToolchain) GetName() string            { return f.name }
func (f fakeToolchain) GetVersion() string         { return f.version }
func (f fakeToolchain) GetSystemName() string      { return f.systemName }
func (f fakeToolchain) GetSystemProcessor() string { return f.systemProcessor }
func (f fakeToolchain) GetCStandard() string       { return f.cStandard }
func (f fakeToolchain) GetCXXStandard() string     { return f.cxxStandard }

type fakeProject struct {
	context.Project
	ports []string
}

func (fakeProject) GetName() string      { return "test-project" }
func (f fakeProject) GetPorts() []string { return f.ports }
