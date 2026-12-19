package common

import (
	"encoding/base64"
	"encoding/json"
	"strings"
)

const npcUpdateNoticePrefix = "__nps_npc_update_v1__"

// NPCUpdateCommand is sent by NPS to a connected NPC over its WORK_MAIN
// signal connection. Version is a release tag such as custom-v0.26.41.1.
type NPCUpdateCommand struct {
	TaskID  string `json:"task_id"`
	Version string `json:"version"`
}

// NPCUpdateNotice is a progress/result message sent from NPC to NPS.
type NPCUpdateNotice struct {
	TaskID  string `json:"task_id"`
	Stage   string `json:"stage"`
	Version string `json:"version,omitempty"`
	Message string `json:"message,omitempty"`
}

// EncodeNPCUpdateNotice encodes an update notice into the health-info text
// channel on WORK_MAIN. Base64 avoids colliding with the "#*#" separator.
func EncodeNPCUpdateNotice(n NPCUpdateNotice) string {
	b, _ := json.Marshal(n)
	return npcUpdateNoticePrefix + base64.RawURLEncoding.EncodeToString(b)
}

// DecodeNPCUpdateNotice decodes a notice received through GetHealthInfo.
func DecodeNPCUpdateNotice(info string, _ bool) (NPCUpdateNotice, bool) {
	var n NPCUpdateNotice
	if !strings.HasPrefix(info, npcUpdateNoticePrefix) {
		return n, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(info, npcUpdateNoticePrefix))
	if err != nil {
		return n, false
	}
	if err := json.Unmarshal(raw, &n); err != nil {
		return n, false
	}
	return n, true
}
