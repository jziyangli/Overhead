package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"syscall/js"
	"time"

	"overhead/internal/core"
)

type browserTransport struct{}

func (browserTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Del("User-Agent")
	r.Header.Set("js.fetch:credentials", "omit")
	r.Header.Set("js.fetch:redirect", "error")
	return http.DefaultTransport.RoundTrip(r)
}

func main() {
	var live *liveSession
	js.Global().Set("overheadLive", js.FuncOf(func(_ js.Value, args []js.Value) any {
		op, input, reply := args[0].String(), args[1].String(), args[2]
		// Fetch must yield to the worker's JS event loop.
		go func() {
			var result liveResult
			var err error
			switch {
			case op == "start":
				var in liveStart
				if json.Unmarshal([]byte(input), &in) != nil {
					err = errors.New("Invalid live settings or saved state")
					break
				}
				client := core.NewClient()
				client.HTTP.Transport = browserTransport{}
				live, err = startLive(in, client)
			case live == nil:
				err = errors.New("Live monitoring has not started")
			case op == "reserve":
				result = live.reserve(time.Now().UTC())
			case op == "poll":
				result, err = live.poll(context.Background())
			case op == "enrich":
				result = live.enrich(context.Background())
			default:
				err = errors.New("Unknown live monitoring operation")
			}
			var out any = result
			if err != nil {
				out = response{Error: err.Error()}
			}
			data, marshalErr := json.Marshal(out)
			if marshalErr != nil {
				reply.Invoke(`{"Error":"Invalid live result"}`)
			} else {
				reply.Invoke(string(data))
			}
		}()
		return nil
	}))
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
