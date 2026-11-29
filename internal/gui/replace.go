package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mcconv/internal/convert"
	"mcconv/internal/translate"
)

// ReplaceRow is one block replacement entered on the page.
type ReplaceRow struct {
	From string `json:"from"`
	To   string `json:"to"`
}

var tablesCache struct {
	sync.Mutex
	dir   string
	stamp time.Time // modification time of tables.json.gz (zero: built-in)
	t     *translate.Tables
}

// tables returns the tables conversions use (updated or built-in), cached
// until tables.json.gz changes.
func (a *App) tables() (*translate.Tables, error) {
	c := &tablesCache
	c.Lock()
	defer c.Unlock()
	p := filepath.Join(a.dataDir, "tables.json.gz")
	var stamp time.Time
	if fi, err := os.Stat(p); err == nil {
		stamp = fi.ModTime()
	}
	if c.t != nil && c.dir == a.dataDir && c.stamp.Equal(stamp) {
		return c.t, nil
	}
	src := translate.BuiltinTables()
	if !stamp.IsZero() {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		src = b
	}
	t, err := translate.Parse(src)
	if err != nil {
		return nil, err
	}
	c.dir, c.stamp, c.t = a.dataDir, stamp, t
	return t, nil
}

// BlockIDs lists the blocks of both editions (ids without "minecraft:")
// with their Japanese names, for the suggestions of the replacement rows.
func (a *App) BlockIDs() (map[string][]BlockInfo, error) {
	t, err := a.tables()
	if err != nil {
		return nil, err
	}
	en := uiEnglish.Load()
	var lang map[string]string
	if !en {
		lang = javaLangJA()
	}
	name := func(javaID string) string {
		if en {
			return englishName(javaID)
		}
		return javaName(lang, javaID)
	}
	var java, bedrock []BlockInfo
	for _, n := range t.JavaBlockNames() {
		java = append(java, BlockInfo{ID: short(n), Name: name(n)})
	}
	for _, n := range t.BedrockBlockNames() {
		bi := BlockInfo{ID: short(n)}
		if j, ok := t.JavaOfBedrock(n); ok {
			bi.Name = name(j)
		} else if t.HasJavaBlock(n) {
			bi.Name = name(n)
		} else if en {
			bi.Name = englishName(n)
		} else {
			bi.Name = bedrockOnlyJA[short(n)]
		}
		bedrock = append(bedrock, bi)
	}
	return map[string][]BlockInfo{"java": java, "bedrock": bedrock}, nil
}

// ReplaceCheck has, for each row, the reason it cannot be used ("" if it
// can) and a notice that does not stop the conversion (add-on / mod blocks).
type ReplaceCheck struct {
	Errors   []string `json:"errors"`
	Warnings []string `json:"warnings"`
}

// CheckReplace checks the rows. target is the edition written.
func (a *App) CheckReplace(target string, rows []ReplaceRow) (ReplaceCheck, error) {
	t, err := a.tables()
	if err != nil {
		return ReplaceCheck{}, err
	}
	toBedrock := target == "bedrock"
	srcEd, dstEd := tr("Java版", "Java"), tr("統合版", "Bedrock")
	srcKind, dstKind := tr("MOD", "mod"), tr("アドオン", "add-on")
	if !toBedrock {
		srcEd, dstEd = dstEd, srcEd
		srcKind, dstKind = dstKind, srcKind
	}
	out := ReplaceCheck{Errors: make([]string, len(rows)), Warnings: make([]string, len(rows))}
	seen := map[string]bool{}
	for i, r := range rows {
		from, to := normID(r.From), normID(r.To)
		switch {
		case from == "" && to == "":
		case from == "" || to == "":
			out.Errors[i] = tr("元のブロックと置き換え先の両方を入力してください", "Enter both the source block and the replacement")
		case seen[from]:
			out.Errors[i] = fmt.Sprintf(tr("「%s」は上の行でも指定しています", "\"%s\" is already used in a row above"), short(from))
		case strings.Contains(from, "["):
			out.Errors[i] = tr("状態 ([…]) は置き換え先にだけ書けます", "States ([…]) can only be written for the replacement")
		default:
			if err := convert.CheckTarget(to); err != nil {
				if convert.IsCustom(to) {
					out.Errors[i] = tr("状態は [名前=値,名前=値] の形で書いてください (例: [stage=1])", "Write states as [name=value,name=value] (e.g. [stage=1])")
				} else {
					out.Errors[i] = fmt.Sprintf(tr("状態 ([…]) は %s のブロックにだけ書けます。標準のブロックは元のブロックから引き継ぎます", "States ([…]) can only be written for %s blocks; standard blocks take them from the source block"), dstKind)
				}
				break
			}
			badFrom, badTo := convert.ReplaceProblem(t, toBedrock, from, to)
			if badFrom {
				out.Errors[i] = fmt.Sprintf(tr("「%s」は %s のブロックIDではありません", "\"%s\" is not a %s block id"), short(from), srcEd)
			} else if badTo {
				out.Errors[i] = fmt.Sprintf(tr("「%s」は %s のブロックIDではありません", "\"%s\" is not a %s block id"), short(to), dstEd)
			}
		}
		if out.Errors[i] == "" && from != "" && to != "" {
			var w []string
			if convert.IsCustom(from) {
				w = append(w, fmt.Sprintf(tr("「%s」は標準のブロックではないので、%s のブロックとして扱います。", "\"%s\" is not a standard block, so it is read as a %s block."), from, srcKind))
			}
			if convert.IsCustom(to) {
				id, _, _ := strings.Cut(to, "[")
				w = append(w, fmt.Sprintf(tr("「%s」は標準のブロックではないので、%s のブロックとしてそのまま書き込みます。その %s が入っていないと正しく表示されません。", "\"%s\" is not a standard block, so it is written as a %s block as it is. It shows correctly only with that %s installed."), id, dstKind, dstKind))
			}
			out.Warnings[i] = strings.Join(w, " ")
		}
		if from != "" {
			seen[from] = true
		}
	}
	return out, nil
}

// normID lower-cases the id (not a state list after it) and adds
// "minecraft:".
func normID(s string) string {
	s = strings.TrimSpace(s)
	id, state, ok := strings.Cut(s, "[")
	id = strings.ToLower(strings.TrimSpace(id))
	if id != "" && !strings.Contains(id, ":") {
		id = "minecraft:" + id
	}
	if ok {
		return id + "[" + state
	}
	return id
}

func short(id string) string { return strings.TrimPrefix(id, "minecraft:") }

// replaceArg checks the rows and returns the -replace value ("" if none).
func (a *App) replaceArg(target string, rows []ReplaceRow) (string, error) {
	chk, err := a.CheckReplace(target, rows)
	if err != nil {
		return "", err
	}
	var parts []string
	for i, r := range rows {
		if m := chk.Errors[i]; m != "" {
			return "", fmt.Errorf(tr("ブロックの置き換え %d 行目: %s", "Block replacement row %d: %s"), i+1, m)
		}
		if from, to := normID(r.From), normID(r.To); from != "" {
			parts = append(parts, from+"="+to)
		}
	}
	return strings.Join(parts, ","), nil
}
