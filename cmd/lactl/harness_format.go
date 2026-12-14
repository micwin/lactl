package main

// This file projects native session records into the portable turn format. The
// native snapshot is kept separately so metadata and branches are never erased.
import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type harness string

const (
	codexHarness harness = "codex"
	openHarness  harness = "opencode"
	piHarness    harness = "pi"
)

func parseHarness(name string) (harness, error) {
	switch h := harness(name); h {
	case codexHarness, openHarness, piHarness:
		return h, nil
	default:
		return "", invalid("unknown harness '%s'; use codex, opencode, or pi.", name)
	}
}

type turn struct {
	Role  string         `json:"role"`
	Parts []portablePart `json:"parts"`
}

type portablePart struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"`
	MIME string `json:"mime,omitempty"`
	Data []byte `json:"data,omitempty"`
}

type portableLog struct {
	NativeID string
	CWD      string
	Turns    []turn
}

const maxHarnessFile = 128 << 20
const maxAttachment = 24 << 20

func nativeID(h harness, identity string) string {
	if h != openHarness {
		return identity
	}
	sum := sha256.Sum256([]byte("lactl-opencode:" + identity))
	return "ses_" + hex.EncodeToString(sum[:])[:26]
}

var openIDPattern = regexp.MustCompile(`^ses_[A-Za-z0-9]{10,64}$`)

func validNativeID(h harness, id string) bool {
	if h == openHarness {
		return openIDPattern.MatchString(id)
	}
	return uuidPattern.MatchString(id)
}

func limitedRead(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxHarnessFile+1))
	if len(data) > maxHarnessFile {
		return nil, invalid("harness snapshot exceeds the 128 MiB limit.")
	}
	return data, err
}

func jsonObject(data []byte) (table, error) {
	var out table
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, invalid("expected a session JSON object.")
	}
	return out, nil
}

func obj(t table, key string) table {
	value, _ := t[key].(table)
	return value
}

func array(t table, key string) []any {
	values, _ := t[key].([]any)
	return values
}

func nativeJSONL(data []byte) ([]table, error) {
	rows := []table{}
	scan := bufio.NewScanner(bytes.NewReader(data))
	scan.Buffer(make([]byte, 65536), maxHarnessFile)
	for scan.Scan() {
		if len(bytes.TrimSpace(scan.Bytes())) == 0 {
			continue
		}
		row, err := jsonObject(scan.Bytes())
		if err != nil {
			return nil, invalid("invalid native JSONL at record %d.", len(rows)+1)
		}
		rows = append(rows, row)
	}
	return rows, scan.Err()
}

func attachmentURL(value string) (portablePart, error) {
	header, encoded, ok := strings.Cut(value, ",")
	if !ok || !strings.HasPrefix(header, "data:") || !strings.HasSuffix(header, ";base64") {
		return portablePart{}, invalid("external attachment reference cannot be migrated safely; use an inline attachment.")
	}
	return attachmentPayload(strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64"), encoded)
}

func attachmentPayload(mime, encoded string) (portablePart, error) {
	if mime == "" || strings.ContainsAny(mime, "\r\n;, ") || len(encoded) > base64.StdEncoding.EncodedLen(maxAttachment) {
		return portablePart{}, invalid("invalid attachment type or attachment exceeds the 24 MiB limit.")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 || len(data) > maxAttachment {
		return portablePart{}, invalid("invalid inline attachment data.")
	}
	kind := "file"
	if strings.HasPrefix(mime, "image/") {
		kind = "image"
	}
	return portablePart{Kind: kind, MIME: mime, Data: data}, nil
}

func attachmentDigest(p portablePart) string {
	sum := sha256.Sum256(p.Data)
	return hex.EncodeToString(sum[:])
}

func attachmentExt(mime string) string {
	switch mime {
	case "application/pdf":
		return ".pdf"
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	default:
		return ".bin"
	}
}

// Pi's portable message shape has text and images. For other file types the
// native message points at an immutable local attachment tracked by digest.
func attachmentMarker(part portablePart, assetsDir string) string {
	return fmt.Sprintf("[lactl attachment %s %s] %s", attachmentDigest(part), part.MIME, filepath.Join(assetsDir, attachmentDigest(part)+attachmentExt(part.MIME)))
}

func readText(value string, attachments map[string]portablePart, assetsDir string) portablePart {
	for _, part := range attachments {
		if value == attachmentMarker(part, assetsDir) {
			return part
		}
	}
	return portablePart{Kind: "text", Text: value}
}

func parseParts(parts []any, attachments map[string]portablePart, assetsDir string) ([]portablePart, error) {
	out := make([]portablePart, 0, len(parts))
	for _, raw := range parts {
		part, ok := raw.(table)
		if !ok {
			return nil, invalid("invalid native message part.")
		}
		var p portablePart
		var err error
		switch text(part, "type", "") {
		case "text", "input_text", "output_text":
			s, ok := part["text"].(string)
			if !ok {
				return nil, invalid("native message has a text part without text.")
			}
			p = readText(s, attachments, assetsDir)
		case "input_image":
			p, err = attachmentURL(text(part, "image_url", ""))
		case "input_file":
			p, err = attachmentURL(text(part, "file_data", ""))
		case "image":
			p, err = attachmentPayload(text(part, "mimeType", ""), text(part, "data", ""))
		case "file":
			p, err = attachmentURL(text(part, "url", ""))
			if err == nil && text(part, "mime", p.MIME) != p.MIME {
				err = invalid("file MIME type disagrees with inline data.")
			}
		default:
			return nil, invalid("unsupported native message part '%s'; original session retained.", text(part, "type", ""))
		}
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func addTurn(log *portableLog, row table, attachments map[string]portablePart, assetsDir string) error {
	role := text(row, "role", "")
	if role == "developer" || role == "system" {
		// Native system prompts are reconstructed by the destination harness.
		return nil
	}
	if role != "user" && role != "assistant" {
		return invalid("unsupported native message role '%s'; original session retained.", role)
	}
	var parts []portablePart
	var err error
	if s, ok := row["content"].(string); ok {
		parts = []portablePart{readText(s, attachments, assetsDir)}
	} else if list, ok := row["content"].([]any); ok {
		parts, err = parseParts(list, attachments, assetsDir)
	} else {
		return invalid("native message has no content list.")
	}
	if err != nil {
		return err
	}
	for _, p := range parts {
		if p.Kind != "text" && role != "user" {
			return invalid("assistant attachments cannot be migrated safely.")
		}
	}
	if len(parts) != 0 {
		log.Turns = append(log.Turns, turn{role, parts})
	}
	return nil
}

func parseNative(h harness, data []byte, attachments map[string]portablePart, assetsDir string) (portableLog, error) {
	out := portableLog{Turns: []turn{}}
	if h == openHarness {
		root, err := jsonObject(data)
		if err != nil {
			return out, invalid("invalid OpenCode export.")
		}
		meta := obj(root, "info")
		if _, ok := root["messages"].([]any); !ok {
			return out, invalid("OpenCode export has no message list.")
		}
		out.NativeID, out.CWD = text(meta, "id", ""), text(meta, "directory", "")
		for _, raw := range array(root, "messages") {
			msg, _ := raw.(table)
			info := obj(msg, "info")
			if text(info, "sessionID", "") != out.NativeID {
				return out, invalid("OpenCode message does not belong to the exported session.")
			}
			nativeParts, ok := msg["parts"].([]any)
			if !ok {
				return out, invalid("OpenCode message has no part list.")
			}
			parts := make([]any, 0, len(nativeParts))
			for _, rawPart := range nativeParts {
				part, _ := rawPart.(table)
				switch text(part, "type", "") {
				case "step-start", "step-finish", "reasoning":
					// Native execution metadata remains in the archived export.
				default:
					parts = append(parts, rawPart)
				}
			}
			if err := addTurn(&out, table{"role": info["role"], "content": parts}, attachments, assetsDir); err != nil {
				return out, err
			}
		}
		return out, nil
	}
	rows, err := nativeJSONL(data)
	if err != nil {
		return out, err
	}
	if len(rows) == 0 {
		return out, invalid("native session log is empty.")
	}
	header := rows[0]
	if h == piHarness {
		if text(header, "type", "") != "session" || header["version"] != float64(3) {
			return out, invalid("unsupported Pi session header.")
		}
		out.NativeID, out.CWD = text(header, "id", ""), text(header, "cwd", "")
		var parent any
		seen := map[string]bool{}
		for _, row := range rows[1:] {
			id := text(row, "id", "")
			if id == "" || seen[id] || row["parentId"] != parent {
				return out, invalid("branched or invalid Pi session cannot be projected without losing history.")
			}
			parent, seen[id] = id, true
			switch text(row, "type", "") {
			case "message":
				if err = addTurn(&out, obj(row, "message"), attachments, assetsDir); err != nil {
					return out, err
				}
			case "model_change", "thinking_level_change", "session_info", "usage", "label":
			default:
				return out, invalid("unsupported Pi entry '%s'; original session retained.", text(row, "type", ""))
			}
		}
		return out, nil
	}
	if text(header, "type", "") != "session_meta" {
		return out, invalid("missing Codex session metadata.")
	}
	meta := obj(header, "payload")
	out.NativeID, out.CWD = text(meta, "id", ""), text(meta, "cwd", "")
	for _, row := range rows[1:] {
		entry := obj(row, "payload")
		switch text(row, "type", "") {
		case "response_item":
			switch text(entry, "type", "") {
			case "message":
				if err = addTurn(&out, entry, attachments, assetsDir); err != nil {
					return out, err
				}
			case "reasoning":
			default:
				return out, invalid("unsupported Codex response item '%s'; original session retained.", text(entry, "type", ""))
			}
		case "event_msg":
			if text(entry, "type", "") == "thread_rolled_back" {
				return out, invalid("rolled-back Codex history cannot be projected safely.")
			}
		case "turn_context", "token_usage_record", "world_state":
		default:
			return out, invalid("unsupported Codex record '%s'; original session retained.", text(row, "type", ""))
		}
	}
	return out, nil
}

func dataURL(part portablePart) string {
	return "data:" + part.MIME + ";base64," + base64.StdEncoding.EncodeToString(part.Data)
}

func renderNative(h harness, id, cwd, title, assetsDir string, turns []turn, now time.Time) ([]byte, error) {
	now = now.UTC()
	timestamp := now.Format(time.RFC3339Nano)
	if h == openHarness {
		messages := make([]table, 0, len(turns))
		for i, t := range turns {
			mid := fmt.Sprintf("msg_%026x", i+1)
			info := table{"id": mid, "sessionID": id, "role": t.Role, "time": table{"created": now.UnixMilli() + int64(i)}, "agent": "build"}
			if t.Role == "user" {
				info["model"] = table{"providerID": "openai", "modelID": "gpt-5.5"}
			} else {
				info["parentID"], info["modelID"], info["providerID"], info["mode"] = fmt.Sprintf("msg_%026x", i), "gpt-5.5", "openai", "build"
				info["path"] = table{"cwd": cwd, "root": cwd}
				info["cost"], info["tokens"], info["finish"] = 0, zeroTokens(), "stop"
			}
			parts := make([]table, 0, len(t.Parts))
			for j, p := range t.Parts {
				part := table{"id": fmt.Sprintf("prt_%013x%013x", i+1, j+1), "sessionID": id, "messageID": mid}
				if p.Kind == "text" {
					part["type"], part["text"] = "text", p.Text
				} else {
					part["type"], part["mime"], part["url"] = "file", p.MIME, dataURL(p)
					part["filename"] = attachmentDigest(p) + attachmentExt(p.MIME)
				}
				parts = append(parts, part)
			}
			messages = append(messages, table{"info": info, "parts": parts})
		}
		return json.Marshal(table{"info": table{
			"id": id, "slug": id, "projectID": "global", "directory": cwd, "title": title,
			"version": "1.18.35", "time": table{"created": now.UnixMilli(), "updated": now.UnixMilli() + int64(len(turns))},
		}, "messages": messages})
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	if h == piHarness {
		if err := enc.Encode(table{"type": "session", "version": 3, "id": id, "timestamp": timestamp, "cwd": cwd}); err != nil {
			return nil, err
		}
		var parent any
		for i, turn := range turns {
			content := make([]table, 0, len(turn.Parts))
			for _, p := range turn.Parts {
				switch p.Kind {
				case "image":
					content = append(content, table{"type": "image", "mimeType": p.MIME, "data": base64.StdEncoding.EncodeToString(p.Data)})
				case "file":
					content = append(content, table{"type": "text", "text": attachmentMarker(p, assetsDir)})
				default:
					content = append(content, table{"type": "text", "text": p.Text})
				}
			}
			entry := table{"role": turn.Role, "content": content, "timestamp": now.UnixMilli() + int64(i)}
			if turn.Role == "assistant" {
				entry["api"], entry["provider"], entry["model"], entry["stopReason"] = "openai-responses", "openai", "gpt-5.5", "stop"
				entry["usage"] = table{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0, "totalTokens": 0, "cost": table{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0, "total": 0}}
			}
			id := fmt.Sprintf("%08x", i+1)
			if err := enc.Encode(table{"type": "message", "id": id, "parentId": parent, "timestamp": timestamp, "message": entry}); err != nil {
				return nil, err
			}
			parent = id
		}
		return buf.Bytes(), nil
	}
	if err := enc.Encode(table{"timestamp": timestamp, "type": "session_meta", "payload": table{
		"id": id, "timestamp": timestamp, "cwd": cwd, "originator": "codex_cli_rs",
		"cli_version": "0.169.1", "source": "cli", "model_provider": "openai",
	}}); err != nil {
		return nil, err
	}
	for _, turn := range turns {
		content := make([]table, 0, len(turn.Parts))
		for _, p := range turn.Parts {
			switch p.Kind {
			case "image":
				content = append(content, table{"type": "input_image", "image_url": dataURL(p)})
			case "file":
				// Codex rollout readers do not consistently accept input_file items.
				content = append(content, table{"type": "input_text", "text": attachmentMarker(p, assetsDir)})
			default:
				kind := "input_text"
				if turn.Role == "assistant" {
					kind = "output_text"
				}
				content = append(content, table{"type": kind, "text": p.Text})
			}
		}
		if err := enc.Encode(table{"timestamp": timestamp, "type": "response_item", "payload": table{
			"type": "message", "role": turn.Role, "content": content,
		}}); err != nil {
			return nil, err
		}
	}
	return buf.Bytes(), nil
}

func zeroTokens() table {
	return table{"input": 0, "output": 0, "reasoning": 0, "cache": table{"read": 0, "write": 0}}
}
