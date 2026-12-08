// Command ordos-board serves a project tracker API and its built interface.
// The board directory contains startup configuration, secrets and data.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/settings"
)

// usage lists server and maintenance commands. Remote commands (acting as an
// authenticated HTTPS client against a running server) are listed separately
// by printRemoteHelp, appended wherever this is printed.
const usage = `Usage: ordos-board [--config FILE]
       ordos-board check [--config FILE]
       ordos-board recover-admin USER [--config FILE]
       ordos-board --version

Configuration defaults to ./config.yaml. Relative paths use the current directory.
Recovery reads initial-password from the configured secrets file.
`

// version is set by the build script; plain go builds report dev.
var version = "dev"

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println("ordos-board " + version)
		return
	}
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run dispatches one command. Local maintenance commands (serve, the
// default; check; recover-admin) operate on this directory's own
// configuration and storage.
// login, logout and every resource noun (user, service-account, role,
// permission, federation, iam-binding) instead act as an authenticated HTTPS
// client against a running server named by a prior `ordos-board login`, and are
// dispatched first so they never touch local configuration at all.
func run(arguments []string) error {
	if len(arguments) > 0 {
		if handled, err := runRemote(context.Background(), os.Stdout, arguments[0], arguments[1:]); handled {
			return err
		}
	}
	filename := "config.yaml"
	var args []string
	for i := 0; i < len(arguments); i++ {
		switch {
		case arguments[i] == "--config":
			i++
			if i == len(arguments) {
				return fmt.Errorf("--config requires a file")
			}
			filename = arguments[i]
		case strings.HasPrefix(arguments[i], "--config="):
			filename = strings.TrimPrefix(arguments[i], "--config=")
		case arguments[i] == "help" || arguments[i] == "--help" || arguments[i] == "-h":
			fmt.Print(usage)
			printRemoteHelp(os.Stdout)
			return nil
		default:
			args = append(args, arguments[i])
		}
	}
	command := ""
	if len(args) > 0 {
		command = args[0]
	}
	if !((command == "" && len(args) == 0) || (command == "check" && len(args) == 1) || (command == "recover-admin" && len(args) == 2)) {
		return fmt.Errorf("%s", usage)
	}
	c, err := settings.ReadFile(filename)
	if err != nil {
		return err
	}
	if command == "check" {
		return nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	unlock, err := lockStartup(c.Database.Path)
	if err != nil {
		return err
	}
	defer func() {
		if unlock != nil {
			unlock()
		}
	}()
	for _, folder := range []string{c.DataDirectory, filepath.Dir(c.Database.Path)} {
		if err := os.MkdirAll(folder, 0700); err != nil {
			return err
		}
	}
	if c.Store.Disk != nil {
		if err := os.MkdirAll(c.Store.Disk.Path, 0700); err != nil {
			return err
		}
	}
	// Encryption material follows data-directory; database and store paths remain cwd-relative.
	board, err := openSettings(context.Background(), dir, c)
	if err != nil {
		return err
	}
	defer board.Close()
	if command == "recover-admin" {
		return board.accounts.RecoverAdministrator(context.Background(), args[1], c.InitialPassword, time.Now())
	}
	if err := board.accounts.InitializeAdministrator(context.Background(), c.InitialAdmin, c.InitialPassword); err != nil {
		return err
	}
	unlock()
	unlock = nil
	return serveBoard(board, dir)
}
