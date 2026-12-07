package wa

import (
	"fmt"
	"strconv"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCompanionReg"

	"github.com/fiandev/wago/internal/model"
)

// ResolveDeviceProps merges optional per-request overrides on top of config defaults.
func ResolveDeviceProps(base model.DeviceProps, override *model.DeviceProps) model.DeviceProps {
	out := base
	if out.OS == "" {
		out.OS = "Windows"
	}
	if out.Platform == "" {
		out.Platform = "desktop"
	}
	if override == nil {
		return out
	}
	if os := strings.TrimSpace(override.OS); os != "" {
		out.OS = os
	}
	if p := strings.TrimSpace(override.Platform); p != "" {
		out.Platform = p
	}
	if v := strings.TrimSpace(override.Version); v != "" {
		out.Version = v
	}
	return out
}

func mapPlatformType(s string) waCompanionReg.DeviceProps_PlatformType {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "uwp", "windows_store":
		return waCompanionReg.DeviceProps_UWP
	case "chrome":
		return waCompanionReg.DeviceProps_CHROME
	case "firefox":
		return waCompanionReg.DeviceProps_FIREFOX
	case "edge":
		return waCompanionReg.DeviceProps_EDGE
	case "safari":
		return waCompanionReg.DeviceProps_SAFARI
	case "opera":
		return waCompanionReg.DeviceProps_OPERA
	case "ie":
		return waCompanionReg.DeviceProps_IE
	case "ipad":
		return waCompanionReg.DeviceProps_IPAD
	case "android_phone", "android":
		return waCompanionReg.DeviceProps_ANDROID_PHONE
	case "android_tablet":
		return waCompanionReg.DeviceProps_ANDROID_TABLET
	case "ios_phone", "iphone":
		return waCompanionReg.DeviceProps_IOS_PHONE
	default:
		return waCompanionReg.DeviceProps_DESKTOP
	}
}

func mapPairClientType(s string) (whatsmeow.PairClientType, string) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "firefox":
		return whatsmeow.PairClientFirefox, "Firefox (Windows)"
	case "edge":
		return whatsmeow.PairClientEdge, "Edge (Windows)"
	case "safari":
		return whatsmeow.PairClientSafari, "Safari (Mac OS)"
	case "opera":
		return whatsmeow.PairClientOpera, "Opera (Windows)"
	case "ie":
		return whatsmeow.PairClientIE, "IE (Windows)"
	case "uwp", "windows_store":
		return whatsmeow.PairClientUWP, "Chrome (Windows)"
	default:
		return whatsmeow.PairClientChrome, fmt.Sprintf("Chrome (%s)", "Windows")
	}
}

func parseAppVersion(s string) *waCompanionReg.DeviceProps_AppVersion {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ".")
	var nums [5]*uint32
	count := 0
	for _, p := range parts {
		if count >= 5 {
			break
		}
		v, err := strconv.ParseUint(strings.TrimSpace(p), 10, 32)
		if err != nil {
			continue
		}
		u := uint32(v)
		nums[count] = &u
		count++
	}
	if count == 0 {
		return nil
	}
	return &waCompanionReg.DeviceProps_AppVersion{
		Primary:    nums[0],
		Secondary:  nums[1],
		Tertiary:   nums[2],
		Quaternary: nums[3],
		Quinary:    nums[4],
	}
}
