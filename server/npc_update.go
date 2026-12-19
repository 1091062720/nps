package server

import (
	"errors"

	"ehang.io/nps/bridge"
	"ehang.io/nps/lib/install"
)

// NPCUpdateClientInfo is an online NPC annotated for the update dashboard.
type NPCUpdateClientInfo struct {
	ClientID   int    `json:"client_id"`
	ClientName string `json:"client_name"`
	Version    string `json:"version"`
	Addr       string `json:"addr"`
	Outdated   bool   `json:"outdated"`
}

// PushNPCUpdate sends an update command to one connected NPC (clientID > 0)
// or to all connected NPCs (clientID == 0).
func PushNPCUpdate(targetVersion string, clientID int) (*bridge.NPCUpdateTask, error) {
	if Bridge == nil {
		return nil, errors.New("服务端尚未初始化")
	}
	if !install.IsValidReleaseTag(targetVersion) {
		return nil, errors.New("目标版本号格式不合法")
	}
	return Bridge.StartNPCUpdate(targetVersion, clientID)
}

// GetNPCUpdateTasks returns recent NPC update tasks.
func GetNPCUpdateTasks(limit int) []*bridge.NPCUpdateTask {
	if Bridge == nil {
		return []*bridge.NPCUpdateTask{}
	}
	return Bridge.GetNPCUpdateTasks(limit)
}

// GetNPCUpdateClients lists connected NPCs and whether they are older than latest.
func GetNPCUpdateClients(latest string) []NPCUpdateClientInfo {
	res := make([]NPCUpdateClientInfo, 0)
	if Bridge == nil {
		return res
	}
	for _, c := range Bridge.OnlineNPCs() {
		res = append(res, NPCUpdateClientInfo{
			ClientID:   c.ClientID,
			ClientName: c.ClientName,
			Version:    c.Version,
			Addr:       c.Addr,
			Outdated:   latest != "" && install.IsVersionOlder(c.Version, latest),
		})
	}
	return res
}
