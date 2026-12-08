package tui

import (
	"fmt"
	"runtime/debug"
)

const template = `
888       888                           
888   o   888                           
888  d8b  888                           
888 d888b 888  8888b.   .d88b.   .d88b. 
888d88888b888     "88b d88P"88b d88""88b
88888P Y88888 .d888888 888  888 888  888
8888P   Y8888 888  888 Y88b 888 Y88..88P
888P     Y888 "Y888888  "Y88888  "Y88P" 
                            888         
                       Y8b d88P         
                        "Y88P"          
v%s
`

func GetLogo() string {
	return fmt.Sprintf(template, GetVersion())
}

func PrintLogo() {
	fmt.Println(GetLogo())
}

func GetVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}

	var revision, dirty string
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			if setting.Value == "true" {
				dirty = "-dirty"
			}
		}
	}

	if revision == "" {
		return "dev"
	}

	return revision[:7] + dirty
}
