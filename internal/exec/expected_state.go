package exec

import "github.com/Khorea1/depengine/internal/state"

func cloneExpectedPreviousState(previous state.ToolState) state.ToolState {
	return previous.Clone()
}
