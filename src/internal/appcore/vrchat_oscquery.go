package appcore

import (
	"bytes"
	"regexp"
	"strconv"
)

// Only the current output log is considered. Match VRChat's own service
// announcement, never URLs, arbitrary ports or message text in the log.
var queryServiceLine = regexp.MustCompile(`^\d{4}\.\d{2}\.\d{2} \d{2}:\d{2}:\d{2} Debug +- +Advertising Service (VRChat-Client-[0-9A-Fa-f]{6,16}) of type OSCQuery on ([0-9]{4,5})\r?$`)

func advertisedVRChatQuery(log []byte) (string, int) {
	i := bytes.LastIndex(log, []byte(" of type OSCQuery on "))
	if i < 0 {
		return "", 0
	}
	line := log[bytes.LastIndexByte(log[:i], '\n')+1:]
	if end := bytes.IndexByte(line, '\n'); end >= 0 {
		line = line[:end]
	}
	match := queryServiceLine.FindSubmatch(line)
	if match == nil {
		return "", 0
	}
	port, _ := strconv.Atoi(string(match[2]))
	if port < 1024 || port > 65535 {
		return "", 0
	}
	return string(match[1]), port
}

// LocalOSCQuery identifies the client advertising OSCQuery in the same
// snapshot as the active world. It is not part of exported photo metadata.
func (c *VRChatWorldCache) LocalOSCQuery() (string, int) {
	return c.oscQueryName, c.oscQueryPort
}
