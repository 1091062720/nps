package common

import "testing"

func TestNPCUpdateNoticeRoundTrip(t *testing.T) {
	in := NPCUpdateNotice{
		TaskID:  "upd-123",
		Stage:   "downloading",
		Version: "0.26.41.1",
		Message: "正在下载 custom-v0.26.41.1",
	}
	encoded := EncodeNPCUpdateNotice(in)
	out, ok := DecodeNPCUpdateNotice(encoded, true)
	if !ok {
		t.Fatal("encoded notice was not recognized")
	}
	if out != in {
		t.Fatalf("round trip mismatch: got %+v want %+v", out, in)
	}
	if _, ok := DecodeNPCUpdateNotice("192.168.1.1:80*#*true", true); ok {
		t.Fatal("ordinary health message must not decode as update notice")
	}
	if _, ok := DecodeNPCUpdateNotice(npcUpdateNoticePrefix+"%%%", true); ok {
		t.Fatal("invalid base64 must not decode as update notice")
	}
}
