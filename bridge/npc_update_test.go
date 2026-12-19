package bridge

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
)

func TestStartNPCUpdateAndNotice(t *testing.T) {
	serverSide, clientSide := net.Pipe()
	defer serverSide.Close()
	defer clientSide.Close()

	b := &Bridge{disconnectTime: 60}
	b.Client.Store(7, &Client{signal: conn.NewConn(serverSide), Version: "0.26.41.1"})

	type result struct {
		task *NPCUpdateTask
		err  error
	}
	done := make(chan result, 1)
	go func() {
		task, err := b.StartNPCUpdate("custom-v0.26.41.1", 0)
		done <- result{task, err}
	}()

	clientConn := conn.NewConn(clientSide)
	_ = clientConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	flag, err := clientConn.ReadFlag()
	if err != nil {
		t.Fatal(err)
	}
	if flag != common.NPC_UPDATE {
		t.Fatalf("flag = %q, want %q", flag, common.NPC_UPDATE)
	}
	payload, err := clientConn.GetShortLenContent()
	if err != nil {
		t.Fatal(err)
	}
	var cmd common.NPCUpdateCommand
	if err := json.Unmarshal(payload, &cmd); err != nil {
		t.Fatal(err)
	}
	if cmd.Version != "custom-v0.26.41.1" || cmd.TaskID == "" {
		t.Fatalf("unexpected command: %+v", cmd)
	}

	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	if got.task == nil || len(got.task.Clients) != 1 || got.task.Clients[0].Status != "sent" {
		t.Fatalf("unexpected initial task: %+v", got.task)
	}

	b.HandleNPCUpdateNotice(7, common.NPCUpdateNotice{TaskID: cmd.TaskID, Stage: "downloading", Message: "下载中"})
	if mid := b.GetNPCUpdateTask(cmd.TaskID); mid == nil || mid.Status != "running" || mid.Clients[0].Status != "downloading" {
		t.Fatalf("unexpected mid task: %+v", mid)
	}
	b.HandleNPCUpdateNotice(7, common.NPCUpdateNotice{TaskID: cmd.TaskID, Stage: "success", Version: "0.26.41.1"})
	final := b.GetNPCUpdateTask(cmd.TaskID)
	if final == nil || final.Status != "success" || final.Clients[0].Status != "success" || final.Clients[0].Version != "0.26.41.1" {
		t.Fatalf("unexpected final task: %+v", final)
	}
	if tasks := b.GetNPCUpdateTasks(5); len(tasks) != 1 || tasks[0].ID != cmd.TaskID {
		t.Fatalf("unexpected task list: %+v", tasks)
	}
}

func TestStartNPCUpdateRequiresOnlineClient(t *testing.T) {
	b := &Bridge{disconnectTime: 60}
	if _, err := b.StartNPCUpdate("custom-v0.26.41.1", 0); err == nil {
		t.Fatal("expected error with no connected clients")
	}
}

func TestMarkNPCUpdateReconnected(t *testing.T) {
	b := &Bridge{disconnectTime: 60}
	b.updateTasks = map[string]*NPCUpdateTask{
		"t1": {
			ID: "t1", TargetVersion: "custom-v0.26.41.3", Status: "running",
			Clients: []*NPCUpdateClientState{{ClientID: 9, Status: "installing"}},
		},
	}
	b.updateOrder = []string{"t1"}

	// Reconnecting with the old version must not be reported as success.
	b.MarkNPCUpdateReconnected(9, "0.26.41.2")
	task := b.GetNPCUpdateTask("t1")
	if task.Status != "failed" || task.Clients[0].Status != "error" || task.Clients[0].Version != "0.26.41.2" {
		t.Fatalf("mismatched reconnect not detected: %+v %+v", task, task.Clients[0])
	}

	b.updateMu.Lock()
	task = b.updateTasks["t1"]
	task.Status = "running"
	task.FinishedAt = ""
	task.Clients[0].Status = "installing"
	b.updateMu.Unlock()
	b.MarkNPCUpdateReconnected(9, "0.26.41.3")
	task = b.GetNPCUpdateTask("t1")
	if task.Status != "success" || task.Clients[0].Status != "success" || task.Clients[0].Version != "0.26.41.3" {
		t.Fatalf("matching reconnect not finalized: %+v %+v", task, task.Clients[0])
	}
}
