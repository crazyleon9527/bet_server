package main

import (
	"fmt"

	"github.com/hashrace/bet-server/pkg/build"
	"github.com/urfave/cli/v2"
)

// versionCmd 版本信息命令
var versionCmd = &cli.Command{
	Name:    "version",
	Aliases: []string{"v"},
	Usage:   "显示版本信息",
	Action: func(c *cli.Context) error {
		fmt.Printf("bet-server %s\n", build.UserVersion())
		return nil
	},
}
