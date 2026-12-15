package runnerstore

import (
	"context"
	"testing"
)

func TestRuntimeInitTaskLifecycle(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()

	if _, _, err := store.Register(ctx, Registration{
		RunnerID: "host-1",
		Version:  "1.0.0",
		Hostname: "localhost",
	}, 30_000_000_000); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	task, err := store.CreateRuntimeInitTask(ctx, RuntimeInitTaskInput{
		RunnerID:         "host-1",
		RuntimeName:      "my-runtime",
		ProjectDir:       "D:/runtimes/my-runtime",
		Entrypoint:       "runtime.py",
		RequirementsPath: "requirements.txt",
		CreateVenv:       true,
		RecreateVenv:     true,
	})
	if err != nil {
		t.Fatalf("CreateRuntimeInitTask() error = %v", err)
	}
	if task.Status != RuntimeInitQueued || task.TaskID == "" || !task.CreateVenv || !task.RecreateVenv {
		t.Fatalf("task = %+v", task)
	}

	claimed, err := store.ClaimRuntimeInitTasks(ctx, "host-1", 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("ClaimRuntimeInitTasks() = %+v, %v", claimed, err)
	}
	if claimed[0].Status != RuntimeInitRunning || claimed[0].TaskID != task.TaskID {
		t.Fatalf("claimed = %+v", claimed[0])
	}

	completed, err := store.CompleteRuntimeInitTask(ctx, "host-1", task.TaskID, RuntimeInitResult{
		EntrypointPath: "D:/runtimes/my-runtime/runtime.py",
		VenvPath:       "D:/runtimes/my-runtime/.venv",
		PythonPath:     "D:/runtimes/my-runtime/.venv/Scripts/python.exe",
		Output:         "created runtime.py\nlevier_runtime import: ok\n",
	})
	if err != nil || completed.Status != RuntimeInitCompleted {
		t.Fatalf("CompleteRuntimeInitTask() = %+v, %v", completed, err)
	}
	if completed.PythonPath == "" || completed.VenvPath == "" || completed.Output == "" {
		t.Fatalf("completed = %+v", completed)
	}

	got, err := store.GetRuntimeInitTask(ctx, task.TaskID)
	if err != nil || got.Status != RuntimeInitCompleted || got.EntrypointPath == "" {
		t.Fatalf("GetRuntimeInitTask() = %+v, %v", got, err)
	}
}
