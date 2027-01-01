package appcore

import (
	"strings"
	"testing"
)

func TestCurrentVRChatQueryService(t *testing.T) {
	const prefix = "2027.01.01 07:28:01 Debug      -  Advertising Service "
	const service = "VRChat-Client-1A2B3C of type OSCQuery on 62007"
	line := prefix + service
	name, port := advertisedVRChatQuery([]byte("other\n" + strings.Replace(line, "62007", "62008", 1) + "\r\n" + line + "\r\nworld\n"))
	if name != "VRChat-Client-1A2B3C" || port != 62007 {
		t.Fatal(name, port)
	}
	for _, bad := range []string{
		"", service, "chat " + line, line + " extra",
		strings.Replace(line, "62007", "80", 1), strings.Replace(line, "62007", "65536", 1),
		strings.Replace(line, "VRChat-Client", "ThirdParty", 1),
		strings.Replace(line, "OSCQuery", "OSC", 1),
	} {
		if name, port := advertisedVRChatQuery([]byte(bad)); port != 0 || name != "" {
			t.Errorf("accepted %q", bad)
		}
	}
}
