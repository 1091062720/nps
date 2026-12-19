package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/file"
	"ehang.io/nps/lib/install"
)

// minNPCUpdateVersion is the first NPC build that understands NPC_UPDATE.
const minNPCUpdateVersion = "0.26.41.1"

// NPCUpdateClientState is the per-client state of a pushed NPC update.
type NPCUpdateClientState struct {
	ClientID   int    `json:"client_id"`
	ClientName string `json:"client_name"`
	Version    string `json:"version"`
	Target     string `json:"target"`
	Status     string `json:"status"`
	Message    string `json:"message"`
}

// NPCUpdateTask describes one broadcast (or single-client) update request.
type NPCUpdateTask struct {
	ID            string                   `json:"id"`
	TargetVersion string                   `json:"target_version"`
	Status        string                   `json:"status"`
	CreatedAt     string                   `json:"created_at"`
	FinishedAt    string                   `json:"finished_at,omitempty"`
	Clients       []*NPCUpdateClientState `json:"clients"`
}

type npcUpdateTarget struct {
	id      int
	remark  string
	version string
	signal  *conn.Conn
}

// NPCOnlineClient is a snapshot of one connected NPC used by the update panel.
type NPCOnlineClient struct {
	ClientID   int    `json:"client_id"`
	ClientName string `json:"client_name"`
	Version    string `json:"version"`
	Addr       string `json:"addr"`
}

// OnlineNPCs returns connected clients that have a live main signal connection.
func (s *Bridge) OnlineNPCs() []NPCOnlineClient {
	res := make([]NPCOnlineClient, 0)
	s.Client.Range(func(key, value interface{}) bool {
		id, ok := key.(int)
		if !ok {
			return true
		}
		cl, ok := value.(*Client)
		if !ok || cl == nil {
			return true
		}
		cl.mu.Lock()
		online := cl.signal != nil
		ver := cl.Version
		cl.mu.Unlock()
		if !online {
			return true
		}
		item := NPCOnlineClient{ClientID: id, Version: ver}
		if c, err := file.GetDb().GetClient(id); err == nil && c != nil {
			item.ClientName = c.Remark
			item.Addr = c.Addr
		}
		res = append(res, item)
		return true
	})
	return res
}

func cloneTask(t *NPCUpdateTask) *NPCUpdateTask {
	if t == nil {
		return nil
	}
	cp := *t
	cp.Clients = make([]*NPCUpdateClientState, 0, len(t.Clients))
	for _, c := range t.Clients {
		cc := *c
		cp.Clients = append(cp.Clients, &cc)
	}
	return &cp
}

func updateStageTerminal(stage string) bool {
	switch stage {
	case "success", "error", "skipped":
		return true
	}
	return false
}

func recomputeNPCUpdateTask(task *NPCUpdateTask) {
	active, failed := 0, 0
	for _, c := range task.Clients {
		if !updateStageTerminal(c.Status) {
			active++
		}
		if c.Status == "error" {
			failed++
		}
	}
	if active > 0 {
		task.Status = "running"
		task.FinishedAt = ""
		return
	}
	if task.FinishedAt == "" {
		task.FinishedAt = time.Now().Format("2006-01-02 15:04:05")
	}
	switch {
	case failed == 0:
		task.Status = "success"
	case failed == len(task.Clients):
		task.Status = "failed"
	default:
		task.Status = "partial"
	}
}

// StartNPCUpdate pushes an update command to one connected NPC (clientID > 0)
// or to every connected NPC (clientID == 0). The returned task tracks delivery
// and per-client progress reported back asynchronously by the NPCs.
func (s *Bridge) StartNPCUpdate(targetVersion string, clientID int) (*NPCUpdateTask, error) {
	if targetVersion == "" {
		return nil, errors.New("目标版本不能为空")
	}
	if s.disconnectTime == 0 && s.OpenTask == nil {
		return nil, errors.New("服务端尚未初始化")
	}

	targets := make([]npcUpdateTarget, 0)
	s.Client.Range(func(key, value interface{}) bool {
		id, ok := key.(int)
		if !ok {
			return true
		}
		if clientID > 0 && id != clientID {
			return true
		}
		cl, ok := value.(*Client)
		if !ok || cl == nil {
			return true
		}
		cl.mu.Lock()
		sig := cl.signal
		ver := cl.Version
		cl.mu.Unlock()
		if sig == nil {
			return true
		}
		t := npcUpdateTarget{id: id, version: ver, signal: sig}
		if c, err := file.GetDb().GetClient(id); err == nil && c != nil {
			t.remark = c.Remark
		}
		targets = append(targets, t)
		return true
	})
	if len(targets) == 0 {
		if clientID > 0 {
			return nil, fmt.Errorf("客户端 #%d 当前不在线", clientID)
		}
		return nil, errors.New("当前没有在线 NPC 客户端")
	}

	now := time.Now()
	task := &NPCUpdateTask{
		ID:            fmt.Sprintf("upd-%d", now.UnixNano()),
		TargetVersion: targetVersion,
		Status:        "running",
		CreatedAt:     now.Format("2006-01-02 15:04:05"),
		Clients:       make([]*NPCUpdateClientState, 0, len(targets)),
	}
	for _, t := range targets {
		task.Clients = append(task.Clients, &NPCUpdateClientState{
			ClientID:   t.id,
			ClientName: t.remark,
			Version:    t.version,
			Target:     targetVersion,
			Status:     "sending",
			Message:    "正在下发更新指令",
		})
	}

	s.updateMu.Lock()
	if s.updateTasks == nil {
		s.updateTasks = make(map[string]*NPCUpdateTask)
	}
	s.updateTasks[task.ID] = task
	s.updateOrder = append(s.updateOrder, task.ID)
	for len(s.updateOrder) > 50 {
		old := s.updateOrder[0]
		s.updateOrder = s.updateOrder[1:]
		delete(s.updateTasks, old)
	}
	s.updateMu.Unlock()

	cmd := common.NPCUpdateCommand{TaskID: task.ID, Version: targetVersion}
	payload, err := json.Marshal(cmd)
	if err != nil {
		s.updateMu.Lock()
		for _, c := range task.Clients {
			c.Status = "error"
			c.Message = "构造更新指令失败: " + err.Error()
		}
		recomputeNPCUpdateTask(task)
		result := cloneTask(task)
		s.updateMu.Unlock()
		return result, nil
	}
	frame := append([]byte(common.NPC_UPDATE), mustFrame(payload)...)
	for i, t := range targets {
		if install.IsVersionOlder(t.version, minNPCUpdateVersion) {
			s.updateMu.Lock()
			task.Clients[i].Status = "error"
			task.Clients[i].Message = "客户端版本过旧，请先手动升级到 " + minNPCUpdateVersion + " 或更新版本"
			s.updateMu.Unlock()
			continue
		}
		_ = t.signal.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, writeErr := t.signal.Write(frame)
		_ = t.signal.SetWriteDeadline(time.Time{})
		if writeErr != nil {
			s.updateMu.Lock()
			task.Clients[i].Status = "error"
			task.Clients[i].Message = "下发失败: " + writeErr.Error()
			s.updateMu.Unlock()
			continue
		}
		s.updateMu.Lock()
		task.Clients[i].Status = "sent"
		task.Clients[i].Message = "指令已下发，等待 NPC 响应"
		s.updateMu.Unlock()
	}
	s.updateMu.Lock()
	recomputeNPCUpdateTask(task)
	result := cloneTask(task)
	s.updateMu.Unlock()
	return result, nil
}

func mustFrame(payload []byte) []byte {
	b, _ := conn.GetLenBytes(payload)
	return b
}

func (s *Bridge) setNPCUpdateClientState(taskID string, clientID int, stage, message, version string) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	task := s.updateTasks[taskID]
	if task == nil {
		return
	}
	for _, c := range task.Clients {
		if c.ClientID != clientID {
			continue
		}
		c.Status = stage
		if message != "" {
			c.Message = message
		}
		if version != "" {
			c.Version = version
		}
		break
	}
	recomputeNPCUpdateTask(task)
}

// HandleNPCUpdateNotice applies a progress message from an NPC update goroutine.
func (s *Bridge) HandleNPCUpdateNotice(clientID int, n common.NPCUpdateNotice) {
	if n.TaskID == "" || n.Stage == "" {
		return
	}
	switch n.Stage {
	case "accepted", "downloading", "installing", "success", "error", "skipped":
	default:
		return
	}
	version := ""
	if n.Stage == "success" {
		version = n.Version
	}
	if n.Stage == "skipped" {
		n.Stage = "skipped"
		if n.Message == "" {
			n.Message = "当前已是最新版本"
		}
	}
	s.setNPCUpdateClientState(n.TaskID, clientID, n.Stage, n.Message, version)
}

// MarkNPCUpdateReconnected finalizes an update once the NPC has restarted and
// reconnected with the target version. If the reconnected version differs,
// the task is marked failed instead of trusting the client's earlier notice.
func (s *Bridge) MarkNPCUpdateReconnected(clientID int, connectedVersion string) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	for _, id := range s.updateOrder {
		task := s.updateTasks[id]
		if task == nil {
			continue
		}
		for _, c := range task.Clients {
			if c.ClientID != clientID || c.Status != "installing" {
				continue
			}
			if install.CompareVersion(task.TargetVersion, connectedVersion) == 0 {
				c.Status = "success"
				c.Version = connectedVersion
				c.Message = "客户端已重启并以新版本上线"
			} else {
				c.Status = "error"
				c.Version = connectedVersion
				c.Message = fmt.Sprintf("客户端已重启，但版本仍为 %s（目标 %s）", connectedVersion, task.TargetVersion)
			}
			recomputeNPCUpdateTask(task)
		}
	}
}

// GetNPCUpdateTask returns a copy of one task, or nil.
func (s *Bridge) GetNPCUpdateTask(taskID string) *NPCUpdateTask {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	return cloneTask(s.updateTasks[taskID])
}

// GetNPCUpdateTasks returns up to limit recent tasks, newest first.
func (s *Bridge) GetNPCUpdateTasks(limit int) []*NPCUpdateTask {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	if limit <= 0 || limit > len(s.updateOrder) {
		limit = len(s.updateOrder)
	}
	res := make([]*NPCUpdateTask, 0, limit)
	for i := len(s.updateOrder) - 1; i >= 0 && len(res) < limit; i-- {
		if t := s.updateTasks[s.updateOrder[i]]; t != nil {
			res = append(res, cloneTask(t))
		}
	}
	return res
}
