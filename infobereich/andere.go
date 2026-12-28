//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "Riegel im Infobereich gibt es nur unter Windows. Die Oberfläche: http://"+standardAdresse)
	os.Exit(2)
}
