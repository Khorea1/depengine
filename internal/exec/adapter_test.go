package exec

import (
	"testing"
)

type removableMockAdapter struct {
	mockAdapter
}

func (r *removableMockAdapter) CanRemove() bool { return true }

type removableFalseMockAdapter struct {
	mockAdapter
}

func (r *removableFalseMockAdapter) CanRemove() bool { return false }

func TestCanRemoveReturnsTrueForRemover(t *testing.T) {
	a := &removableMockAdapter{mockAdapter{kindValue: "removable"}}
	if !a.CanRemove() {
		t.Fatal("CanRemove should be true for adapter implementing Remover")
	}
}

func TestCanRemoveReturnsFalseWhenRemoverSaysFalse(t *testing.T) {
	a := &removableFalseMockAdapter{mockAdapter{kindValue: "removable-false"}}
	if a.CanRemove() {
		t.Fatal("CanRemove should be false when adapter.Remover.CanRemove() returns false")
	}
}
