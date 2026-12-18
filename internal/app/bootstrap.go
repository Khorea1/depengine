package app

import (
	"os"

	"github.com/Khorea1/depengine/internal/container"
	"github.com/Khorea1/depengine/internal/deb"
	"github.com/Khorea1/depengine/internal/dmg"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/exec"
	gitadapter "github.com/Khorea1/depengine/internal/git"
	"github.com/Khorea1/depengine/internal/httpdownload"
	"github.com/Khorea1/depengine/internal/localartifactadapter"
	"github.com/Khorea1/depengine/internal/msi"
	pkgadapter "github.com/Khorea1/depengine/internal/pkg"
	"github.com/Khorea1/depengine/internal/windowsinstaller"
)

// InitAdapters installs the built-in implementations for embedded callers.
func InitAdapters() { initAdapters(nil) }

// InitConfiguredAdapters is the CLI composition root. Only the operator can
// select executable extensions, independently of the project and catalog.
func InitConfiguredAdapters() error {
	path, hasPath := os.LookupEnv("DEPENGINE_LUA_ADAPTER")
	pin, hasPin := os.LookupEnv("DEPENGINE_LUA_ADAPTER_SHA256")
	if !hasPath && !hasPin {
		InitAdapters()
		return nil
	}
	adapter, err := ecosystem.LoadLuaNPM(path, pin)
	if err != nil {
		return err
	}
	initAdapters(adapter)
	return nil
}

func initAdapters(external exec.AdapterV2) {
	exec.Register(exec.NewNativeAdapter(""))
	exec.RegisterNativeManagerAliases()
	ecosystem.RegisterAll("paru", external)
	exec.Register(gitadapter.NewGitAdapter())
	exec.Register(localartifactadapter.NewAdapter())
	exec.Register(httpdownload.NewHTTPAdapter())
	exec.Register(deb.NewAdapter())
	exec.Register(httpdownload.NewGitHubAdapter())
	exec.Register(httpdownload.NewAppImageAdapter())
	exec.Register(httpdownload.NewAndroidAdapter())
	exec.Register(msi.NewAdapter())
	exec.Register(container.NewContainerAdapter())
	exec.Register(windowsinstaller.NewEXEAdapter())
	exec.Register(windowsinstaller.NewMSIXAdapter())
	exec.Register(windowsinstaller.NewAPPXAdapter())
	exec.Register(pkgadapter.NewAdapter())
	exec.Register(dmg.NewAdapter())
	for _, adapter := range exec.WindowsAdapters() {
		exec.Register(adapter)
	}
}

func NormalizeArgs(args []string) []string {
	out := make([]string, len(args))
	for i, arg := range args {
		if len(arg) > 2 && arg[0] == '-' && arg[1] != '-' {
			out[i] = "-" + arg
		} else {
			out[i] = arg
		}
	}
	return out
}
