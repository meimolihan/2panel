package service

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/2panel-dev/2panel/internal/dto"
	"github.com/2panel-dev/2panel/internal/secure"
)

func parseParamDefs(raw string) ([]dto.ScriptParamDef, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var defs []dto.ScriptParamDef
	if err := json.Unmarshal([]byte(raw), &defs); err != nil {
		return nil, fmt.Errorf("解析脚本参数失败: %w", err)
	}
	for i := range defs {
		defs[i].Key = strings.TrimSpace(defs[i].Key)
		if defs[i].Key == "" {
			return nil, fmt.Errorf("脚本参数缺少 key")
		}
		switch defs[i].Type {
		case "", "text":
			defs[i].Type = "text"
		case "number", "boolean", "select", "password":
		default:
			return nil, fmt.Errorf("不支持的脚本参数类型: %s", defs[i].Type)
		}
	}
	return defs, nil
}

func normalizeParamDefs(raw string) (string, error) {
	defs, err := parseParamDefs(raw)
	if err != nil {
		return "", err
	}
	if len(defs) == 0 {
		return "", nil
	}
	out, err := json.Marshal(defs)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// resolveParamValues merges defaults with submitted values, validates required
// fields and returns both the clear values (for env injection) and a redacted
// snapshot (for the record/log).
func resolveParamValues(defs []dto.ScriptParamDef, submitted map[string]string) (map[string]string, map[string]string, error) {
	values := make(map[string]string)
	redacted := make(map[string]string)
	for _, def := range defs {
		value := strings.TrimSpace(submitted[def.Key])
		if value == "" {
			value = def.Default
		}
		if def.Required && strings.TrimSpace(value) == "" {
			return nil, nil, fmt.Errorf("脚本参数 [%s] 为必填项", def.LabelOrDefault())
		}
		switch def.Type {
		case "number":
			if value != "" {
				if _, err := strconv.ParseFloat(value, 64); err != nil {
					return nil, nil, fmt.Errorf("脚本参数 [%s] 必须是数字", def.LabelOrDefault())
				}
			}
		case "boolean":
			if value != "" {
				switch strings.ToLower(value) {
				case "true", "false", "1", "0", "yes", "no":
				default:
					return nil, nil, fmt.Errorf("脚本参数 [%s] 必须是布尔值", def.LabelOrDefault())
				}
			}
		case "select":
			if value != "" && len(def.Options) > 0 {
				ok := false
				for _, opt := range def.Options {
					if opt == value {
						ok = true
						break
					}
				}
				if !ok {
					return nil, nil, fmt.Errorf("脚本参数 [%s] 不在可选范围内", def.LabelOrDefault())
				}
			}
		}
		if value != "" {
			values[def.Key] = value
		}
		if def.Type == "password" {
			redacted[def.Key] = secure.Mask(value)
		} else {
			redacted[def.Key] = value
		}
	}
	// Preserve extra keys only when no definitions were declared (raw mode).
	if len(defs) == 0 {
		for k, v := range submitted {
			values[k] = v
			redacted[k] = v
		}
	}
	return values, redacted, nil
}

func encodeParamValues(values map[string]string) string {
	if len(values) == 0 {
		return ""
	}
	encrypted := secure.EncryptMap(values)
	keys := make([]string, 0, len(encrypted))
	for k := range encrypted {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(map[string]string, len(encrypted))
	for _, k := range keys {
		out[k] = encrypted[k]
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return ""
	}
	return string(raw)
}

func decodeParamValues(raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]string{}
	}
	var stored map[string]string
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return map[string]string{}
	}
	return secure.DecryptMap(stored)
}

func encodeEnvMap(values map[string]string) string {
	return encodeParamValues(values)
}

func decodeEnvMap(raw string) map[string]string {
	return decodeParamValues(raw)
}

func parseEnvMap(raw string) (map[string]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var values map[string]string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, fmt.Errorf("解析脚本环境变量失败: %w", err)
	}
	// Encrypt any clear-text values before persistence.
	return secure.EncryptMap(values), nil
}

func redactEnv(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for k := range values {
		out[k] = secure.Mask("x")
	}
	return out
}

func redactEnvJSON(raw string) string {
	values := decodeEnvMap(raw)
	if len(values) == 0 {
		return ""
	}
	out, err := json.Marshal(redactEnv(values))
	if err != nil {
		return ""
	}
	return string(out)
}

// preserveMaskedSecrets replaces UI placeholders with the previously stored
// decrypted value so a partial edit cannot wipe secrets.
func preserveMaskedSecrets(incoming, previous map[string]string) map[string]string {
	out := make(map[string]string, len(incoming))
	for k, v := range incoming {
		if v == secure.Mask("x") || v == "********" {
			out[k] = previous[k]
			continue
		}
		out[k] = v
	}
	return out
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func splitChannels(raw string) []string {
	var out []string
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

func paramEnv(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys)*2)
	for _, k := range keys {
		safeKey := strings.ToUpper(strings.ReplaceAll(k, "-", "_"))
		out = append(out, "P_"+safeKey+"="+values[k], k+"="+values[k])
	}
	return out
}
