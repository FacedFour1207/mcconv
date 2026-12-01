package gui

import (
	"os"
	"path/filepath"
)

// minecraftDir is the Java launcher's game folder.
func minecraftDir() string { return filepath.Join(os.Getenv("APPDATA"), ".minecraft") }

// javaSavesDir is the default Java launcher's saves folder.
func javaSavesDir() string { return filepath.Join(minecraftDir(), "saves") }

// savesLabel names javaSavesDir in the list of save locations.
const savesLabel = `.minecraft\saves`

// bedrockWorldDirs returns the minecraftWorlds folders of every Bedrock
// profile (GDK builds keep one per user; older UWP builds one per install).
func bedrockWorldDirs() []string {
	var out []string
	users, _ := filepath.Glob(filepath.Join(os.Getenv("APPDATA"), "Minecraft Bedrock", "Users", "*", "games", "com.mojang", "minecraftWorlds"))
	out = append(out, users...)
	uwp := filepath.Join(os.Getenv("LOCALAPPDATA"), "Packages", "Microsoft.MinecraftUWP_8wekyb3d8bbwe", "LocalState", "games", "com.mojang", "minecraftWorlds")
	if st, err := os.Stat(uwp); err == nil && st.IsDir() {
		out = append(out, uwp)
	}
	return out
}

// settingsPath is the file the page's settings are saved in.
func settingsPath() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "mcconv", "settings.json")
}
