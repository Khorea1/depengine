package ecosystem

import "debug/buildinfo"

// stubGoBuildInfo replaces the executable reader for tests that exercise
// observation without compiling a real Go binary.
func stubGoBuildInfo(adapter *GoAdapter, info *buildinfo.BuildInfo) *buildinfo.BuildInfo {
	if info == nil {
		info = &buildinfo.BuildInfo{}
	}
	adapter.readBuildInfo = func(string) (*buildinfo.BuildInfo, error) {
		return info, nil
	}
	return info
}

// stubGoBuildInfoError makes build-info inspection fail with err.
func stubGoBuildInfoError(adapter *GoAdapter, err error) {
	adapter.readBuildInfo = func(string) (*buildinfo.BuildInfo, error) {
		return nil, err
	}
}
