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
