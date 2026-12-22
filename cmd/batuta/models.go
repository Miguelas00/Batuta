package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/Miguelas00/Batuta/internal/aadata"
	"github.com/Miguelas00/Batuta/internal/app"
	"github.com/Miguelas00/Batuta/internal/config"
)

// cmdModels: `batuta modelos` (actualizar ya) y `batuta modelos clave [quitar]`.
func cmdModels(ctx context.Context, args []string) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	switch strings.Join(args, " ") {
	case "":
	case "clave":
		key, err := readKey()
		if err != nil {
			return fail(err)
		}
		if err := aadata.SaveKey(key); err != nil {
			return fail(err)
		}
		fmt.Println("Clave guardada en", aadata.KeyPath())
		if os.Getenv(aadata.KeyEnv) != "" {
			fmt.Println(yellow("⚠ La variable " + aadata.KeyEnv + " está definida y tiene prioridad sobre esta clave."))
		}
	case "clave quitar":
		if err := aadata.RemoveKey(); err != nil {
			return fail(err)
		}
		fmt.Println("Clave borrada. Los datos ya descargados se siguen usando.")
		return 0
	default:
		fmt.Fprintln(os.Stderr, "uso: batuta modelos [clave [quitar]]")
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if _, err := app.RefreshModelData(ctx, true); err != nil {
		return fail(err)
	}
	fmt.Printf("✓ Puntuaciones del %s (Artificial Analysis, https://artificialanalysis.ai).\n", config.DataDate())
	fmt.Println("  Batuta las actualiza solo una vez por semana al abrirlo. Míralas con `batuta providers`.")
	return 0
}

// readKey pide la clave sin enseñarla; también la acepta por una tubería.
func readKey() (string, error) {
	var key string
	if fd := os.Stdin.Fd(); term.IsTerminal(fd) {
		fmt.Print("Pega tu clave de Artificial Analysis y pulsa Enter (no se verá): ")
		b, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return "", err
		}
		key = string(b)
	} else {
		line, err := bufio.NewReader(io.LimitReader(os.Stdin, 4096)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		key = line
	}
	if key = strings.TrimSpace(key); key == "" {
		return "", errors.New("no has escrito ninguna clave")
	}
	return key, nil
}
