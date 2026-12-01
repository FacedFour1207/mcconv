//go:build !windows

package gui

import (
	"os"
	"path/filepath"
)

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

// minecraftDir is the Java launcher's game folder.
func minecraftDir() string { return filepath.Join(home(), ".minecraft") }

// javaSavesDir is the default Java launcher's saves folder.
func javaSavesDir() string { return filepath.Join(minecraftDir(), "saves") }

// savesLabel names javaSavesDir in the list of save locations.
const savesLabel = "~/.minecraft/saves"

// bedrockWorldDirs returns the worlds folder of the Bedrock launcher for
// Linux (mcpelauncher, not made by Mojang), if it is installed.
func bedrockWorldDirs() []string {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" || !filepath.IsAbs(data) {
		data = filepath.Join(home(), ".local", "share")
	}
	var out []string
	for _, d := range []string{
		filepath.Join(data, "mcpelauncher", "games", "com.mojang", "minecraftWorlds"),
		// the Flatpak build keeps its data inside its own folder
		filepath.Join(home(), ".var", "app", "io.mrarm.mcpelauncher", "data", "mcpelauncher", "games", "com.mojang", "minecraftWorlds"),
	} {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// settingsPath is the file the page's settings are saved in.
func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(home(), ".config")
	}
	return filepath.Join(dir, "mcconv", "settings.json")
}
