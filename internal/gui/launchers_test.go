package gui

import (
	"os"
	"path/filepath"
	"testing"
)

// The launchers' folders are found in the layouts their source code uses.
func TestLauncherSaveDirs(t *testing.T) {
	mk := func(root string, files map[string]string) {
		for p, body := range files {
			full := filepath.Join(root, filepath.FromSlash(p))
			if body == "/" {
				os.MkdirAll(full, 0o755)
				continue
			}
			os.MkdirAll(filepath.Dir(full), 0o755)
			os.WriteFile(full, []byte(body), 0o644)
		}
	}
	check := func(t *testing.T, got []launcherSaves, want map[string]string) {
		t.Helper()
		seen := map[string]string{}
		for _, l := range got {
			seen[l.Label()] = l.Dir
		}
		for label, dir := range want {
			if seen[label] != dir {
				t.Errorf("%s: %q, want %q", label, seen[label], dir)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%d found, want %d: %v", len(got), len(want), seen)
		}
	}

	t.Run("windows", func(t *testing.T) {
		root := t.TempDir()
		app, prof := filepath.Join(root, "AppData"), filepath.Join(root, "Steve")
		moved := filepath.Join(root, "D", "prism")
		mk(app, map[string]string{
			"PrismLauncher/prismlauncher.cfg":                         "[General]\nInstanceDir=" + moved + "\n",
			"ModrinthApp/profiles/Fabric 1.21/saves":                  "/",
			"ModrinthApp/profiles/no saves yet/mods":                  "/",
			"com.modrinth.theseus/profiles/Old/saves":                 "/",
			"ATLauncher/instances/VanillaMinecraft/instance.json":     `{"launcher":{"name":"Vanilla Minecraft"}}`,
			"ATLauncher/instances/VanillaMinecraft/saves":             "/",
			"gdlauncher_carbon/data/instances/my_pack/instance.json":  `{"name":"My Pack"}`,
			"gdlauncher_carbon/data/instances/my_pack/instance/saves": "/",
			"gdlauncher_next/instances/Legacy/saves":                  "/",
		})
		mk(moved, map[string]string{
			"A/instance.cfg":       "[General]\nname=Alex's pack\n",
			"A/minecraft/saves":    "/",
			"B/.minecraft/saves":   "/", // only .minecraft: that one
			"C/minecraft/saves":    "/", // both: minecraft
			"C/.minecraft/saves":   "/",
			".tmp/minecraft/saves": "/", // hidden folders are not instances
		})
		mk(prof, map[string]string{
			"curseforge/minecraft/Instances/All the Mods/minecraftinstance.json": `{"name":"All the Mods 10"}`,
			"curseforge/minecraft/Instances/All the Mods/saves":                  "/",
		})
		got := launcherSaveDirsIn(sysPaths{goos: "windows", home: prof, appData: app, userProf: prof})
		check(t, got, map[string]string{
			"Prism Launcher · Alex's pack":   filepath.Join(moved, "A", "minecraft", "saves"),
			"Prism Launcher · B":             filepath.Join(moved, "B", ".minecraft", "saves"),
			"Prism Launcher · C":             filepath.Join(moved, "C", "minecraft", "saves"),
			"Modrinth · Fabric 1.21":         filepath.Join(app, "ModrinthApp", "profiles", "Fabric 1.21", "saves"),
			"Modrinth · Old":                 filepath.Join(app, "com.modrinth.theseus", "profiles", "Old", "saves"),
			"ATLauncher · Vanilla Minecraft": filepath.Join(app, "ATLauncher", "instances", "VanillaMinecraft", "saves"),
			"GDLauncher · My Pack":           filepath.Join(app, "gdlauncher_carbon", "data", "instances", "my_pack", "instance", "saves"),
			"GDLauncher · Legacy":            filepath.Join(app, "gdlauncher_next", "instances", "Legacy", "saves"),
			"CurseForge · All the Mods 10":   filepath.Join(prof, "curseforge", "minecraft", "Instances", "All the Mods", "saves"),
		})
	})

	t.Run("linux", func(t *testing.T) {
		home := t.TempDir()
		data, conf := filepath.Join(home, ".local", "share"), filepath.Join(home, ".config")
		mk(home, map[string]string{
			".local/share/PrismLauncher/instances/Main/minecraft/saves":                                  "/",
			".var/app/org.prismlauncher.PrismLauncher/data/PrismLauncher/instances/Flat/minecraft/saves": "/",
			".local/share/ModrinthApp/profiles/P/saves":                                                  "/",
			".config/com.modrinth.theseus/profiles/Q/saves":                                              "/",
			".local/share/atlauncher/instances/X/saves":                                                  "/",
			"Documents/curseforge/minecraft/Instances/Y/saves":                                           "/",
		})
		got := launcherSaveDirsIn(sysPaths{goos: "linux", home: home, xdgData: data, xdgConfig: conf})
		check(t, got, map[string]string{
			"Prism Launcher · Main": filepath.Join(data, "PrismLauncher", "instances", "Main", "minecraft", "saves"),
			"Prism Launcher · Flat": filepath.Join(home, ".var", "app", "org.prismlauncher.PrismLauncher", "data", "PrismLauncher", "instances", "Flat", "minecraft", "saves"),
			"Modrinth · P":          filepath.Join(data, "ModrinthApp", "profiles", "P", "saves"),
			"Modrinth · Q":          filepath.Join(conf, "com.modrinth.theseus", "profiles", "Q", "saves"),
			"ATLauncher · X":        filepath.Join(data, "atlauncher", "instances", "X", "saves"),
			"CurseForge · Y":        filepath.Join(home, "Documents", "curseforge", "minecraft", "Instances", "Y", "saves"),
		})
	})
}
