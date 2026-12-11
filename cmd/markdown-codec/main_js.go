// Package main exposes the F1 converter to standalone document windows.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/grejojoby/mindmax/internal/notefile"
)

func main() {
	codec := js.Global().Get("Object").New()
	codec.Set("read", js.FuncOf(func(_ js.Value, args []js.Value) any {
		src := make([]byte, args[0].Length())
		js.CopyBytesToGo(src, args[0])
		file, reason := notefile.Standalone(src, args[1].String())
		if file == nil {
			return map[string]any{"reason": reason}
		}
		return map[string]any{"doc": string(file.Doc)}
	}))
	codec.Set("write", js.FuncOf(func(_ js.Value, args []js.Value) any {
		src := make([]byte, args[0].Length())
		js.CopyBytesToGo(src, args[0])
		out, err := notefile.RewriteStandalone(src, json.RawMessage(args[1].String()), json.RawMessage(args[2].String()))
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		bytes := js.Global().Get("Uint8Array").New(len(out))
		js.CopyBytesToJS(bytes, out)
		return map[string]any{"bytes": bytes}
	}))
	js.Global().Set("mindmaxMarkdownCodec", codec)
	select {}
}
