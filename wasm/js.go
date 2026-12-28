//go:build js && wasm

package main

import (
	"fmt"
	"syscall/js"
)

// A panic in a callback would stop the whole Go program, and with it the JS
// API, so both wrappers recover and report errors to JS instead.

// syncFunc wraps fn as a JS function that returns fn's result, or an error
// value that wrapAPI turns into a thrown Error.
// fn must not block: JS is waiting on it.
func syncFunc(fn func(args []js.Value) (any, error)) js.Func {
	return js.FuncOf(func(_ js.Value, args []js.Value) (result any) {
		var err error
		func() {
			defer recoverInto(&err)
			result, err = fn(args)
		}()
		if err != nil {
			// Go can't throw into JS without panicking, so errors are
			// returned as values that wrapAPI's JS wrapper throws.
			return map[string]any{errorMarker: true, "message": err.Error()}
		}
		return result
	})
}

// asyncFunc wraps fn as a JS function returning a Promise. fn validates and
// copies its arguments synchronously, then returns work to run on a goroutine.
func asyncFunc(fn func(args []js.Value) (func() (any, error), error)) js.Func {
	return js.FuncOf(func(_ js.Value, args []js.Value) any {
		var (
			work func() (any, error)
			err  error
		)
		func() {
			defer recoverInto(&err)
			work, err = fn(args)
		}()
		return newPromise(func(resolve, reject js.Value) {
			if err != nil {
				reject.Invoke(jsError(err))
				return
			}
			go func() {
				var (
					v      any
					runErr error
				)
				func() {
					defer recoverInto(&runErr)
					v, runErr = work()
				}()
				if runErr != nil {
					reject.Invoke(jsError(runErr))
					return
				}
				resolve.Invoke(v)
			}()
		})
	})
}

func newPromise(executor func(resolve, reject js.Value)) js.Value {
	handler := js.FuncOf(func(_ js.Value, args []js.Value) any {
		executor(args[0], args[1])
		return nil
	})
	// The Promise constructor calls the executor synchronously, so the
	// handler can be released right away.
	defer handler.Release()
	return js.Global().Get("Promise").New(handler)
}

func recoverInto(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("pixelsound: internal error: %v", r)
	}
}

func jsError(err error) js.Value {
	return js.Global().Get("Error").New(err.Error())
}

func bytesArg(args []js.Value, i int) ([]byte, error) {
	if len(args) <= i {
		return nil, fmt.Errorf("argument %d is required: expected a Uint8Array", i+1)
	}
	v := args[i]
	if !v.InstanceOf(js.Global().Get("Uint8Array")) {
		return nil, fmt.Errorf("argument %d must be a Uint8Array, e.g. new Uint8Array(await file.arrayBuffer())", i+1)
	}
	b := make([]byte, v.Get("length").Int())
	js.CopyBytesToGo(b, v)
	return b, nil
}

func numberArg(args []js.Value, i int) (float64, error) {
	if len(args) <= i || args[i].Type() != js.TypeNumber {
		return 0, fmt.Errorf("argument %d must be a number", i+1)
	}
	return args[i].Float(), nil
}

func boolArg(args []js.Value, i int) bool {
	return len(args) > i && args[i].Truthy()
}

const errorMarker = "__pixelsoundError"

// wrapAPI wraps raw Go functions in plain JS functions that throw sync errors.
func wrapAPI(raw map[string]any) js.Value {
	wrap := js.Global().Get("Function").New("raw", "marker", `
		const api = {};
		for (const [name, value] of Object.entries(raw)) {
			api[name] = typeof value !== "function" ? value : (...args) => {
				const result = value(...args);
				if (result && result[marker] === true) throw new Error("pixelsound." + name + ": " + result.message);
				return result;
			};
		}
		return Object.freeze(api);`)
	return wrap.Invoke(js.ValueOf(raw), errorMarker)
}
