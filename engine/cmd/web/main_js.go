package main

import (
	"encoding/json"
	"syscall/js"
)

func main() {
	js.Global().Set("overheadReplay", js.FuncOf(func(_ js.Value, args []js.Value) any {
		var input request
		if len(args) != 1 || json.Unmarshal([]byte(args[0].String()), &input) != nil {
			return `{"Error":"Invalid replay data"}`
		}
		result, err := replay(input)
		if err != nil {
			result = response{Error: err.Error()}
		}
		data, err := json.Marshal(result)
		if err != nil {
			return `{"Error":"Invalid flight data"}`
		}
		return string(data)
	}))
	select {}
}
