//go:build js && wasm

package main

import (
	"encoding/json"
	"syscall/js"

	"zendraw/internal/engine"
)

func main() {
	eng := engine.NewEngine()

	api := js.Global().Get("Object").New()

	api.Set("onPointerDown", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 7 {
			return nil
		}
		eng.OnPointerDown(
			args[0].Float(),
			args[1].Float(),
			args[2].Float(),
			args[3].Int(),
			args[4].Bool(),
			args[5].Bool(),
			args[6].Float(),
		)
		return nil
	}))

	api.Set("onPointerMove", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 6 {
			return nil
		}
		eng.OnPointerMove(
			args[0].Float(),
			args[1].Float(),
			args[2].Float(),
			args[3].Int(),
			args[4].Bool(),
			args[5].Float(),
		)
		return nil
	}))

	api.Set("onPointerUp", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 2 {
			return nil
		}
		eng.OnPointerUp(args[0].Float(), args[1].Float())
		return nil
	}))

	api.Set("onDoubleClick", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 2 {
			return nil
		}
		eng.OnDoubleClick(args[0].Float(), args[1].Float())
		return nil
	}))

	api.Set("onWheel", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 5 {
			return nil
		}
		eng.OnWheel(
			args[0].Float(),
			args[1].Float(),
			args[2].Bool(),
			args[3].Float(),
			args[4].Float(),
		)
		return nil
	}))

	api.Set("setTool", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 1 {
			eng.SetTool(engine.Tool(args[0].String()))
		}
		return nil
	}))

	api.Set("setColor", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 1 {
			eng.SetColor(args[0].String())
		}
		return nil
	}))

	api.Set("setStrokeSize", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 1 {
			eng.SetStrokeSize(args[0].Float())
		}
		return nil
	}))

	api.Set("commitText", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 4 {
			eng.CommitText(args[0].String(), args[1].String(), args[2].Float(), args[3].Float())
		}
		return nil
	}))

	api.Set("commitRectLabel", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 2 {
			eng.CommitRectLabel(args[0].String(), args[1].String())
		}
		return nil
	}))

	api.Set("undo", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		eng.Undo()
		return nil
	}))

	api.Set("redo", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		eng.Redo()
		return nil
	}))

	api.Set("deleteSelected", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		eng.DeleteSelected()
		return nil
	}))

	api.Set("selectAll", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		eng.SelectAll()
		return nil
	}))

	api.Set("copySelected", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		return eng.CopySelected()
	}))

	api.Set("paste", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		eng.Paste()
		return nil
	}))

	api.Set("duplicate", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		eng.Duplicate()
		return nil
	}))

	api.Set("addImage", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 5 {
			return ""
		}
		return eng.AddImage(
			args[0].Float(),
			args[1].Float(),
			args[2].Float(),
			args[3].Float(),
			args[4].String(),
		)
	}))

	api.Set("clear", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		eng.Clear()
		return nil
	}))

	api.Set("resetCamera", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		eng.ResetCamera()
		return nil
	}))

	api.Set("exportJSON", js.FuncOf(func(_ js.Value, _ []js.Value) any {
		out, err := eng.ExportJSON()
		if err != nil {
			return ""
		}
		return out
	}))

	api.Set("importJSON", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) < 1 {
			return "missing json argument"
		}
		if err := eng.ImportJSON(args[0].String()); err != nil {
			return err.Error()
		}
		return ""
	}))

	api.Set("getRenderState", js.FuncOf(func(_ js.Value, args []js.Value) any {
		force := len(args) >= 1 && args[0].Bool()
		if !force && !eng.IsDirty() {
			return ""
		}
		state := eng.GetRenderState()
		b, err := json.Marshal(state)
		if err != nil {
			return ""
		}
		return string(b)
	}))

	js.Global().Set("ZenEngine", api)

	select {}
}
