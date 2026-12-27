// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"context"
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ThingsPanel/thingspanel-plugin-roborock-lan/internal/roborock"
)

func Schema() map[string]any {
	return map[string]any{"type": "object", "title": "石头局域网只读接入", "required": []string{"source_id", "host", "device_id"}, "properties": map[string]any{
		"source_id":        map[string]any{"type": "string", "title": "接入点唯一编号"},
		"host":             map[string]any{"type": "string", "title": "设备局域网 IP 或主机名"},
		"port":             map[string]any{"type": "integer", "title": "TCP 端口", "default": 58867, "minimum": 1, "maximum": 65535},
		"device_id":        map[string]any{"type": "string", "title": "已授权设备的固定 ID（绑定后保持不变）"},
		"local_key":        map[string]any{"type": "string", "title": "已授权设备 localKey（或使用环境变量）", "format": "password", "writeOnly": true},
		"local_key_env":    map[string]any{"type": "string", "title": "保存 localKey 的环境变量名（与上项二选一）"},
		"protocol_version": map[string]any{"type": "string", "title": "设备协议版本（按授权清单 pv 填写）", "enum": []string{"1.0", "L01"}, "default": "1.0"},
		"timeout_ms":       map[string]any{"type": "integer", "title": "单次完整采集超时（毫秒）", "default": 6000, "minimum": 100, "maximum": 30000},
	}}
}

type config struct {
	address, id, key, version string
	timeout                   time.Duration
}

func integer(cfg map[string]any, name string, def, min, max int) (int, error) {
	raw, ok := cfg[name]
	if !ok {
		return def, nil
	}
	var n float64
	switch v := raw.(type) {
	case int:
		n = float64(v)
	case int64:
		n = float64(v)
	case float64:
		n = v
	default:
		return 0, fmt.Errorf("%s must be an integer", name)
	}
	if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < float64(min) || n > float64(max) {
		return 0, fmt.Errorf("%s outside allowed range", name)
	}
	return int(n), nil
}

func parseConfig(raw map[string]any) (config, error) {
	var c config
	cfg, err := driverConfig(raw)
	if err != nil {
		return c, err
	}
	for _, k := range []string{"source_id", "host", "device_id"} {
		if value(cfg, k) == "" || len(value(cfg, k)) > 255 {
			return c, fmt.Errorf("%s is required and must be at most 255 characters", k)
		}
	}
	host := value(cfg, "host")
	if strings.ContainsAny(host, "/\\@?# \t\r\n") || strings.Contains(host, ":") && net.ParseIP(host) == nil {
		return c, fmt.Errorf("host must be an IP address or hostname")
	}
	port, err := integer(cfg, "port", 58867, 1, 65535)
	if err != nil {
		return c, err
	}
	timeout, err := integer(cfg, "timeout_ms", 6000, 100, 30000)
	if err != nil {
		return c, err
	}
	c.version = "1.0"
	if v, ok := cfg["protocol_version"]; ok {
		s, valid := v.(string)
		if !valid || s != "1.0" && s != "L01" {
			return c, fmt.Errorf("protocol_version must be 1.0 or L01")
		}
		c.version = s
	}
	key, _ := cfg["local_key"].(string)
	env := value(cfg, "local_key_env")
	if key != "" && env != "" {
		return c, fmt.Errorf("set only one of local_key and local_key_env")
	}
	if env != "" {
		for i, r := range env {
			if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9') {
				return c, fmt.Errorf("invalid local_key_env name")
			}
		}
		key = os.Getenv(env)
	}
	if len(key) != 16 {
		return c, fmt.Errorf("authorized localKey must contain 16 ASCII characters")
	}
	for _, r := range key {
		if r < 33 || r > 126 {
			return c, fmt.Errorf("authorized localKey must contain 16 printable ASCII characters")
		}
	}
	c.address = net.JoinHostPort(host, strconv.Itoa(port))
	c.id = value(cfg, "device_id")
	c.key = key
	c.timeout = time.Duration(timeout) * time.Millisecond
	return c, nil
}

func read(ctx context.Context, raw map[string]any) (config, map[string]any, error) {
	c, err := parseConfig(raw)
	if err != nil {
		return c, nil, err
	}
	call, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	data, err := roborock.Status(call, c.address, c.key, c.version)
	return c, data, err
}

// Discover validates the configured device by an authenticated get_status request;
// it does not scan the LAN or report an unverified configured device as online.
func Discover(ctx context.Context, cfg map[string]any) ([]Device, error) {
	c, _, err := read(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return []Device{{ID: c.id, Name: "石头扫地机器人 " + c.id, Description: "已通过局域网 get_status 校验；只读"}}, nil
}

func Collect(ctx context.Context, cfg map[string]any) (map[string]map[string]any, error) {
	c, data, err := read(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return map[string]map[string]any{c.id: data}, nil
}
