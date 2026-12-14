package workflow

import (
	"context"
	"testing"
)

func TestZeroValueEngineAndStore(t *testing.T) {
	var st MemoryStore
	if err := st.Save(context.Background(), &State{RunID: "r1", Status: StatusRunning}); err != nil {
		t.Fatalf("MemoryStore.Save: %v", err)
	}

	var eng Engine
	ran := false
	err := eng.Execute(context.Background(), "r2", "test", func(r *Run) error {
		return r.Do("step1", func(context.Context) error {
			ran = true
			return nil
		})
	})
	if err != nil || !ran {
		t.Fatalf("Engine.Execute = %v, ran=%v", err, ran)
	}
}
