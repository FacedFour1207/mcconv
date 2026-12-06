package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"

	"mcconv/internal/sysinfo"
)

// commonBindings are the functions the page calls (window.mcXxx) that work
// the same on every system. Each window adds its own for dialogs, opening
// folders and dropped files.
func commonBindings(app *App, store *uiStore) map[string]any {
	return map[string]any{
		"mcState":           app.State,
		"mcWorlds":          app.Worlds,
		"mcInspect":         app.Inspect,
		"mcDestinations":    app.Destinations,
		"mcStart":           app.Start,
		"mcCancel":          app.Cancel,
		"mcPause":           app.Pause,
		"mcUpdateData":      app.UpdateData,
		"mcSaveVersions":    app.SaveVersions,
		"mcBlockIDs":        app.BlockIDs,
		"mcCheckReplace":    app.CheckReplace,
		"mcGenInfo":         app.GenInfo,
		"mcCheckSpace":      app.CheckSpace,
		"mcDeleteGenerated": app.DeleteGenerated,
		"mcStoreSet":        store.Set,
		"mcSetLang":         app.SetLang,
		// whether a remembered save folder is still there
		"mcIsDir": func(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() },
	}
}

// totalMemoryMB returns the installed RAM (0 if unknown).
func totalMemoryMB() int { return sysinfo.TotalMemoryMB() }

var errorType = reflect.TypeOf((*error)(nil)).Elem()

// callBinding calls f with the JSON array args, the way the WebView2
// window does: the arguments are decoded into f's parameter types, and a
// last error result becomes the error.
func callBinding(f any, args json.RawMessage) (any, error) {
	v := reflect.ValueOf(f)
	t := v.Type()
	if t.Kind() != reflect.Func {
		return nil, errors.New("not a function")
	}
	var raw []json.RawMessage
	if len(args) > 0 {
		if err := json.Unmarshal(args, &raw); err != nil {
			return nil, fmt.Errorf("bad arguments: %w", err)
		}
	}
	if len(raw) != t.NumIn() {
		return nil, fmt.Errorf("%d arguments, want %d", len(raw), t.NumIn())
	}
	in := make([]reflect.Value, len(raw))
	for i, r := range raw {
		p := reflect.New(t.In(i))
		if err := json.Unmarshal(r, p.Interface()); err != nil {
			return nil, fmt.Errorf("argument %d: %w", i+1, err)
		}
		in[i] = p.Elem()
	}
	out := v.Call(in)
	if n := len(out); n > 0 && t.Out(n-1) == errorType {
		if e := out[n-1]; !e.IsNil() {
			return nil, e.Interface().(error)
		}
		out = out[:n-1]
	}
	switch len(out) {
	case 0:
		return nil, nil
	case 1:
		return out[0].Interface(), nil
	}
	return nil, errors.New("too many results")
}
