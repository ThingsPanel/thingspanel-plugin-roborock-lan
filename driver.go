// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 ThingsPanel contributors
package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/ThingsPanel/thingspanel-plugin-roborock-lan/internal/roborock"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type machine struct{ ID, Name, Description string }
type target struct {
	address, id, version, key string
	wait                      time.Duration
}

func Schema() map[string]any {
	props := map[string]any{
		"source_id":        map[string]any{"type": "string", "title": "接入点编号"},
		"host":             map[string]any{"type": "string", "title": "机器人 IP 或主机名"},
		"device_id":        map[string]any{"type": "string", "title": "设备编号"},
		"port":             map[string]any{"type": "integer", "title": "TCP 端口", "default": 58867, "minimum": 1, "maximum": 65535},
		"protocol_version": map[string]any{"type": "string", "title": "协议版本", "enum": []string{"1.0", "L01"}, "default": "1.0"},
		"timeout_ms":       map[string]any{"type": "integer", "title": "超时（毫秒）", "default": 6000, "minimum": 100, "maximum": 30000},
		"local_key":        map[string]any{"type": "string", "title": "本地密钥（与环境变量二选一）", "format": "password", "writeOnly": true},
		"local_key_env":    map[string]any{"type": "string", "title": "本地密钥环境变量名"},
	}
	return map[string]any{"title": "石头局域网", "type": "object", "required": []string{"source_id", "host", "device_id"}, "properties": props}
}

var hostLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
var envVar = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*$`)
var badInput = errors.New("invalid vacuum address, credentials or connection settings")

func number(cfg map[string]any, key string, def, min, max int) (int, error) {
	v, exists := cfg[key]
	if !exists {
		return def, nil
	}
	n, err := strconv.Atoi(fmt.Sprint(v))
	if err != nil || n < min || n > max {
		return 0, badInput
	}
	return n, nil
}
func parseConfig(cfg map[string]any) (target, error) {
	host, id := value(cfg, "host"), value(cfg, "device_id")
	if len(host) > 253 || id == "" || value(cfg, "source_id") == "" || strings.ContainsAny(id, "\r\n\x00") {
		return target{}, badInput
	}
	if net.ParseIP(host) == nil {
		for _, label := range strings.Split(host, ".") {
			if !hostLabel.MatchString(label) {
				return target{}, badInput
			}
		}
	}
	port, err := number(cfg, "port", 58867, 1, 65535)
	if err != nil {
		return target{}, err
	}
	ms, err := number(cfg, "timeout_ms", 6000, 100, 30000)
	if err != nil {
		return target{}, err
	}
	version := value(cfg, "protocol_version")
	if version == "" {
		version = "1.0"
	}
	if version != "1.0" && version != "L01" {
		return target{}, badInput
	}
	local, _ := cfg["local_key"].(string)
	if name := value(cfg, "local_key_env"); name != "" {
		if local != "" || !envVar.MatchString(name) {
			return target{}, badInput
		}
		local = os.Getenv(name)
	}
	if len(local) != 16 || strings.IndexFunc(local, func(r rune) bool { return r < 32 || r > 126 }) >= 0 {
		return target{}, badInput
	}
	if bound := value(cfg, "remote_id"); bound != "" && bound != id {
		return target{}, badInput
	}
	return target{net.JoinHostPort(host, strconv.Itoa(port)), id, version, local, time.Duration(ms) * time.Millisecond}, nil
}
func Discover(ctx context.Context, cfg map[string]any) ([]machine, error) {
	data, err := Collect(ctx, cfg)
	if err != nil {
		return nil, err
	}
	for id := range data {
		return []machine{{id, "石头扫地机器人 " + id, "局域网状态"}}, nil
	}
	return nil, badInput
}
func Collect(ctx context.Context, cfg map[string]any) (map[string]map[string]any, error) {
	dest, err := parseConfig(cfg)
	if err != nil {
		return nil, err
	}
	call, cancel := context.WithTimeout(ctx, dest.wait)
	defer cancel()
	result, err := roborock.Status(call, dest.address, dest.version, dest.key)
	if err != nil {
		return nil, err
	}
	values := map[string]any{}
	for _, field := range []string{"battery", "state", "error_code", "clean_time", "clean_area", "fan_power", "in_cleaning", "water_box_mode", "mop_mode", "dock_type", "dry_status"} {
		raw, found := result[field]
		if !found && field != "battery" && field != "state" {
			continue
		}
		n, err := strconv.ParseInt(string(raw), 10, 64)
		if err != nil || n < 0 || field == "battery" && n > 100 || field == "state" && n > 65535 {
			return nil, errors.New("missing or invalid vacuum status field: " + field)
		}
		values[field] = n
	}
	return map[string]map[string]any{dest.id: values}, nil
}
