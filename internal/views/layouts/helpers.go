package layouts

import "github.com/a-h/templ"

func wsAttributes(wide bool) templ.Attributes {
	if wide {
		return nil
	}
	return templ.Attributes{"hx-ws:connect": "/ws"}
}
