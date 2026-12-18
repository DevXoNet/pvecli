// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0

package pve

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// Get calls a Proxmox API GET endpoint and returns the decoded "data" field.
func (c *Client) Get(path string, query map[string]string) (interface{}, error) {
	if len(query) > 0 {
		values := url.Values{}
		for key, value := range query {
			if value != "" {
				values.Set(key, value)
			}
		}
		if encoded := values.Encode(); encoded != "" {
			path += "?" + encoded
		}
	}
	return c.decodeData(func(target interface{}) error {
		return c.doRequest(http.MethodGet, path, target)
	})
}

// Write calls a Proxmox API endpoint with form-encoded parameters.
func (c *Client) Write(method, path string, form map[string]string) (interface{}, error) {
	return c.decodeData(func(target interface{}) error {
		return c.doRequestWithData(method, path, form, target)
	})
}

func (c *Client) decodeData(call func(interface{}) error) (interface{}, error) {
	var wrap struct {
		Data json.RawMessage `json:"data"`
	}
	if err := call(&wrap); err != nil {
		return nil, err
	}
	if len(wrap.Data) == 0 || string(wrap.Data) == "null" {
		return nil, nil
	}
	var data interface{}
	if err := json.Unmarshal(wrap.Data, &data); err != nil {
		return nil, fmt.Errorf("decode api data: %w", err)
	}
	return data, nil
}

// ResolveNode returns the requested node, or the first online node.
func (c *Client) ResolveNode(preferred string) (string, error) {
	if preferred != "" {
		return preferred, nil
	}
	nodes, err := c.GetNodes()
	if err != nil {
		return "", err
	}
	for _, node := range nodes {
		if node.Status == "online" {
			return node.Node, nil
		}
	}
	if len(nodes) > 0 {
		return nodes[0].Node, nil
	}
	return "", fmt.Errorf("no Proxmox nodes found")
}

// RequireNode returns the requested node. Without one it returns the only
// node of a single-node cluster; in a larger cluster it fails, because a
// command that changes a node must not pick one implicitly.
func (c *Client) RequireNode(preferred string) (string, error) {
	if preferred != "" {
		return preferred, nil
	}
	nodes, err := c.GetNodes()
	if err != nil {
		return "", err
	}
	switch len(nodes) {
	case 0:
		return "", fmt.Errorf("no Proxmox nodes found")
	case 1:
		return nodes[0].Node, nil
	}
	names := make([]string, 0, len(nodes))
	for _, node := range nodes {
		names = append(names, node.Node)
	}
	sort.Strings(names)
	return "", fmt.Errorf("--node is required in a cluster with %d nodes (%s)", len(nodes), strings.Join(names, ", "))
}

// BoolForm encodes a Proxmox boolean form value.
func BoolForm(value bool) string {
	if value {
		return "1"
	}
	return "0"
}
