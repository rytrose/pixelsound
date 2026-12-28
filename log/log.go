// Package log writes to stderr, which is the browser console under WASM.
package log

import (
	"fmt"
	"os"
)

func Println(v ...interface{}) {
	fmt.Fprintln(os.Stderr, v...)
}

func Printf(format string, v ...interface{}) {
	fmt.Fprintf(os.Stderr, format+"\n", v...)
}
