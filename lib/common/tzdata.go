package common

// Embed IANA timezone data so containers built from scratch (no system
// /usr/share/zoneinfo) still honor TZ=Asia/Shanghai and other zones.
import _ "time/tzdata"
