package vrclink

import (
	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

const maxAvatarOSCSamples = 128

type avatarOSCBasisSample struct {
	Float      float64
	HasFloat   bool
	Bool       bool
	HasBool    bool
	ReceivedAt time.Time
}

func avatarOSCBasisAddressAffectsBasis(address string, cfg appcore.Config) bool {
	canonicalAddress := canonicalAvatarOSCBasisAddress(address)
	if canonicalAddress == "" {
		return false
	}
	for _, key := range avatarOSCBasisAddressKeys(cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix, true) {
		if canonicalAddress == key {
			return true
		}
	}
	return false
}

func avatarOSCBasisAddressKeys(prefix string, includeSigns bool) []string {
	_, positionRoot, forwardRoot, signSuffix := avatarOSCBasisAddressScheme(prefix)
	keys := make([]string, 0, 12)
	for _, root := range []string{positionRoot, forwardRoot} {
		for _, axis := range []string{"x", "y", "z"} {
			keys = append(keys, root+"/"+axis)
			if includeSigns {
				keys = append(keys, root+"/"+axis+signSuffix)
			}
		}
	}
	return keys
}

func avatarOSCBasisAddressFilterPattern(prefix string) string {
	keys := avatarOSCBasisAddressKeys(prefix, true)
	parts := make([]string, 0, len(keys)*2)
	for _, key := range keys {
		quoted := regexp.QuoteMeta(key)
		parts = append(parts, quoted)
		parts = append(parts, regexp.QuoteMeta("/avatar/parameters/"+key))
	}
	return strings.Join(parts, "|")
}

func avatarBeaconOSCAddressFilterPattern(prefix string) string {
	pattern := avatarOSCBasisAddressFilterPattern(prefix)
	versionKeys := []string{
		"AvatarBeacon/version",
		"/avatar/parameters/AvatarBeacon/version",
	}
	for _, key := range versionKeys {
		pattern += "|" + regexp.QuoteMeta(key)
	}
	return pattern
}

func avatarOSCBasisAddressScheme(prefix string) (scheme string, positionRoot string, forwardRoot string, signSuffix string) {
	prefix = canonicalAvatarOSCBasisAddress(prefix)
	if prefix == "" {
		prefix = "avatar_beacon"
	}
	scheme = "custom"
	positionRoot = strings.TrimSuffix(prefix, "/") + "/p"
	forwardRoot = strings.TrimSuffix(prefix, "/") + "/f"
	signSuffix = "Sign"
	switch {
	case strings.EqualFold(prefix, "avatar_beacon"):
		scheme = "AvatarBeacon"
		positionRoot = "avatar_beacon/coord"
		forwardRoot = "avatar_beacon/forward"
	case strings.EqualFold(prefix, "ATG") || strings.HasPrefix(strings.ToUpper(prefix), "ATG/"):
		scheme = "ATG"
		positionRoot = strings.TrimSuffix(prefix, "/") + "/p"
		forwardRoot = strings.TrimSuffix(prefix, "/") + "/r"
		signSuffix = "+"
	}
	return scheme, positionRoot, forwardRoot, signSuffix
}

func canonicalAvatarOSCBasisAddress(address string) string {
	address = strings.TrimSpace(address)
	address = strings.TrimPrefix(address, "/avatar/parameters/")
	address = strings.TrimPrefix(address, "avatar/parameters/")
	return strings.Trim(address, "/")
}

func (s avatarOSCBasisSample) floatValue() (float64, bool) {
	switch {
	case s.HasFloat:
		return s.Float, true
	case s.HasBool:
		if s.Bool {
			return 1, true
		}
		return 0, true
	default:
		return 0, false
	}
}

func (s avatarOSCBasisSample) boolValue() (bool, bool) {
	switch {
	case s.HasBool:
		return s.Bool, true
	case s.HasFloat:
		return s.Float > 0, true
	default:
		return false, false
	}
}

func decodeAvatarOSCBasisSample(typeTags string, payload []byte) (avatarOSCBasisSample, bool) {
	if len(typeTags) < 2 || typeTags[0] != ',' {
		return avatarOSCBasisSample{}, false
	}
	switch typeTags[1] {
	case 'f':
		if len(payload) < 4 {
			return avatarOSCBasisSample{}, false
		}
		return avatarOSCBasisSample{Float: float64(math.Float32frombits(binary.BigEndian.Uint32(payload[:4]))), HasFloat: true, ReceivedAt: time.Now()}, true
	case 'd':
		if len(payload) < 8 {
			return avatarOSCBasisSample{}, false
		}
		return avatarOSCBasisSample{Float: math.Float64frombits(binary.BigEndian.Uint64(payload[:8])), HasFloat: true, ReceivedAt: time.Now()}, true
	case 'i':
		if len(payload) < 4 {
			return avatarOSCBasisSample{}, false
		}
		return avatarOSCBasisSample{Float: float64(int32(binary.BigEndian.Uint32(payload[:4]))), HasFloat: true, ReceivedAt: time.Now()}, true
	case 'h':
		if len(payload) < 8 {
			return avatarOSCBasisSample{}, false
		}
		return avatarOSCBasisSample{Float: float64(int64(binary.BigEndian.Uint64(payload[:8]))), HasFloat: true, ReceivedAt: time.Now()}, true
	case 'T':
		return avatarOSCBasisSample{Bool: true, HasBool: true, ReceivedAt: time.Now()}, true
	case 'F':
		return avatarOSCBasisSample{Bool: false, HasBool: true, ReceivedAt: time.Now()}, true
	default:
		return avatarOSCBasisSample{}, false
	}
}

func formatAvatarOSCBasisSampleValue(sample avatarOSCBasisSample) string {
	value := "<invalid>"
	if sample.HasFloat {
		value = fmt.Sprintf("%.6g", sample.Float)
	} else if sample.HasBool {
		if sample.Bool {
			value = "true"
		} else {
			value = "false"
		}
	}
	if sample.ReceivedAt.IsZero() {
		return value
	}
	return value + "@" + sample.ReceivedAt.Format("15:04:05")
}

func latestAvatarOSCSampleTime(samples map[string]avatarOSCBasisSample, roots ...string) time.Time {
	var latest time.Time
	for address, sample := range samples {
		canonicalAddress := canonicalAvatarOSCBasisAddress(address)
		for _, root := range roots {
			if strings.HasPrefix(canonicalAddress, canonicalAvatarOSCBasisAddress(root)) && !sample.ReceivedAt.IsZero() {
				if latest.IsZero() || sample.ReceivedAt.After(latest) {
					latest = sample.ReceivedAt
				}
			}
		}
	}
	if latest.IsZero() {
		return time.Now()
	}
	return latest
}

func latestAvatarOSCParameterSample(samples map[string]avatarOSCBasisSample) (string, time.Time) {
	var latestAddress string
	var latestTime time.Time
	for address, sample := range samples {
		if sample.ReceivedAt.IsZero() {
			continue
		}
		if latestTime.IsZero() || sample.ReceivedAt.After(latestTime) {
			latestTime = sample.ReceivedAt
			latestAddress = address
		}
	}
	return latestAddress, latestTime
}
