package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mbalazy/pm-cli/internal/storage"
)

func TestToggleFocus(t *testing.T) {
	store := newTestStore(t)
	ids := func() []string {
		fp, err := storage.PlanFocus(store, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return fp.Tasks
	}

	t.Run("adds, then removes, leaving no item behind", func(t *testing.T) {
		res, err := ToggleFocus(store, ToggleFocusInput{TaskID: "t-1"})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Focused || res.Date != storage.Today() || len(res.TaskIDs) != 1 {
			t.Fatalf("res = %+v", res)
		}
		if got := ids(); len(got) != 1 || got[0] != "t-1" {
			t.Fatalf("plan = %v", got)
		}
		res, err = ToggleFocus(store, ToggleFocusInput{TaskID: "t-1"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Focused || len(res.TaskIDs) != 0 || res.TaskIDs == nil {
			t.Fatalf("res = %+v", res)
		}
	})
	t.Run("a missing task is not found, an empty id a validation error", func(t *testing.T) {
		_, err := ToggleFocus(store, ToggleFocusInput{TaskID: "t-999"})
		if !errors.Is(err, storage.ErrTaskNotFound) {
			t.Fatalf("err = %v", err)
		}
		var ve *ValidationError
		if _, err := ToggleFocus(store, ToggleFocusInput{}); !errors.As(err, &ve) {
			t.Fatalf("err = %v", err)
		}
		if got := ids(); len(got) != 0 {
			t.Fatalf("a refused toggle must write nothing: %v", got)
		}
	})
	t.Run("an old focus.yaml is no longer read", func(t *testing.T) {
		stale := "date: 2020-01-01\ntasks:\n  - t-1\n"
		if err := os.WriteFile(filepath.Join(store.RootDir(), "focus.yaml"), []byte(stale), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := ToggleFocus(store, ToggleFocusInput{TaskID: "t-1"})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Focused || res.Date != storage.Today() || len(res.TaskIDs) != 1 {
			t.Fatalf("the toggle works off the plan, not the old file: %+v", res)
		}
	})
	t.Run("an item already planned for another window moves to today, and back to the week", func(t *testing.T) {
		store := newTestStore(t)
		if _, err := PlanAdd(store, PlanAddInput{Project: "test", Text: "the big one", Task: "t-1", When: "later"}); err != nil {
			t.Fatal(err)
		}
		if res, err := ToggleFocus(store, ToggleFocusInput{TaskID: "t-1"}); err != nil || !res.Focused {
			t.Fatalf("on: %v %+v", err, res)
		}
		pf, _ := storage.ReadPlan(store.ProjectDir("test"))
		if len(pf.Items) != 1 || pf.Items[0].When != storage.Today() {
			t.Fatalf("the existing item is moved, not doubled: %+v", pf.Items)
		}
		if res, err := ToggleFocus(store, ToggleFocusInput{TaskID: "t-1"}); err != nil || res.Focused {
			t.Fatalf("off: %v %+v", err, res)
		}
		pf, _ = storage.ReadPlan(store.ProjectDir("test"))
		if len(pf.Items) != 1 || pf.Items[0].When != storage.PlanWeekString(time.Now()) {
			t.Fatalf("an item with its own text goes back to the week: %+v", pf.Items)
		}
	})
}
