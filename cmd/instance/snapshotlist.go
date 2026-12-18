// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package instance

import (
	"net/url"
	"sort"
	"time"

	"pvecli/config"
	"pvecli/internal/output"
	"pvecli/internal/pve"

	"github.com/spf13/cobra"
)

var snapshotListCmd = &cobra.Command{
	Use:           "list <vmid>",
	Short:         "List the snapshots of a VM or container",
	Args:          cobra.ExactArgs(1),
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		client := pve.NewClient(cfg)
		node, kind, err := FindInstance(client, args[0])
		if err != nil {
			return err
		}
		data, err := client.Get("/nodes/"+url.PathEscape(node)+"/"+url.PathEscape(kind)+"/"+url.PathEscape(args[0])+"/snapshot", nil)
		if err != nil {
			return err
		}
		return output.Print(snapshotRows(data))
	},
}

// snapshotRows turns the API list into rows sorted by time, without the
// "current" pseudo-entry, with readable dates.
func snapshotRows(data interface{}) []map[string]interface{} {
	items, _ := data.([]interface{})
	rows := make([]map[string]interface{}, 0, len(items))
	for _, item := range items {
		snap, ok := item.(map[string]interface{})
		if !ok || snap["name"] == "current" {
			continue
		}
		row := map[string]interface{}{"name": snap["name"]}
		if parent, ok := snap["parent"]; ok {
			row["parent"] = parent
		}
		if description, ok := snap["description"].(string); ok && description != "" {
			row["description"] = description
		}
		if when, ok := snap["snaptime"].(float64); ok {
			row["snaptime"] = int64(when)
			row["created"] = time.Unix(int64(when), 0).Format(time.RFC3339)
		}
		row["vmstate"] = snap["vmstate"] != nil && snap["vmstate"] != float64(0)
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ti, _ := rows[i]["snaptime"].(int64)
		tj, _ := rows[j]["snaptime"].(int64)
		return ti < tj
	})
	return rows
}

func init() {
	snapshotCmd.AddCommand(snapshotListCmd)
}
