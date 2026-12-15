package runnerstore

import (
	"context"
	"testing"
)

func TestAppInitTaskLifecycle(t *testing.T) {
	store := New(testPool(t))
	ctx := context.Background()

	if _, _, err := store.Register(ctx, Registration{
		RunnerID: "host-1",
		Version:  "1.0.0",
		Hostname: "localhost",
	}, 30_000_000_000); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	task, err := store.CreateAppInitTask(ctx, AppInitTaskInput{
		RunnerID:    "host-1",
		AppName:     "my-app",
		ProjectDir:  "D:/apps/my-app",
		RuntimeName: "echo1",
		MCPRefs:     "github",
	})
	if err != nil {
		t.Fatalf("CreateAppInitTask() error = %v", err)
	}
	if task.Status != AppInitQueued || task.TaskID == "" {
		t.Fatalf("task = %+v", task)
	}

	claimed, err := store.ClaimAppInitTasks(ctx, "host-1", 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("ClaimAppInitTasks() = %+v, %v", claimed, err)
	}
	if claimed[0].Status != AppInitRunning || claimed[0].TaskID != task.TaskID {
		t.Fatalf("claimed = %+v", claimed[0])
	}

	prepared, err := store.SetAppInitIdentity(ctx, "host-1", task.TaskID, "app-1")
	if err != nil || prepared.AppID != "app-1" {
		t.Fatalf("SetAppInitIdentity() = %+v, %v", prepared, err)
	}

	completed, err := store.CompleteAppInitTask(ctx, "host-1", task.TaskID, AppInitResult{
		CredentialsPath:   "D:/apps/my-app/.levier/credentials.json",
		ProjectConfigPath: "D:/apps/my-app/.levier.json",
	})
	if err != nil || completed.Status != AppInitCompleted {
		t.Fatalf("CompleteAppInitTask() = %+v, %v", completed, err)
	}
	if completed.CredentialsPath != "D:/apps/my-app/.levier/credentials.json" {
		t.Fatalf("completed = %+v", completed)
	}

	if _, err := store.ClaimAppInitTasks(ctx, "host-1", 1); err != nil {
		t.Fatalf("ClaimAppInitTasks() after completion error = %v", err)
	}
}
