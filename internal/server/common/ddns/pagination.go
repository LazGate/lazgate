package ddns

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
)

// Follow only same-origin links on the original resource. Never send a token
// to a pagination URL supplied by another host, userinfo, or redirect.
func requestJSON(ctx context.Context, client *http.Client, base, scheme, method, path string, token Token, body, result any, allowed ...int) (int, error) {
	var all reflect.Value
	if result != nil {
		v := reflect.ValueOf(result)
		if v.Kind() == reflect.Pointer && v.Elem().Kind() == reflect.Slice {
			all = reflect.MakeSlice(v.Elem().Type(), 0, 0)
		}
	}
	origin, err := url.Parse(base + path)
	if err != nil {
		return 0, errors.New("DDNS: некорректный адрес API")
	}
	seen := map[string]bool{}
	for page := 0; page < 100; page++ {
		if seen[path] {
			return 0, errors.New("DDNS: повтор страницы API")
		}
		seen[path] = true
		var headers http.Header
		status, err := requestJSONPage(ctx, client, base, scheme, method, path, token, body, result, &headers)
		if err != nil && !isProviderStatus(err, 400) {
			if isProviderStatus(err, allowed...) {
				return status, nil
			}
			return status, err
		}
		relation := "next"
		if status == 400 {
			relation = "first"
		}
		next := ""
		for _, link := range strings.Split(headers.Get("Link"), ",") {
			parts := strings.Split(link, ";")
			if len(parts) < 2 {
				continue
			}
			for _, p := range parts[1:] {
				if strings.TrimSpace(p) == `rel="`+relation+`"` {
					next = strings.Trim(strings.TrimSpace(parts[0]), "<>")
				}
			}
		}
		if status >= 200 && status < 300 && all.IsValid() {
			all = reflect.AppendSlice(all, reflect.ValueOf(result).Elem())
		}
		if next == "" {
			if all.IsValid() && status >= 200 && status < 300 {
				reflect.ValueOf(result).Elem().Set(all)
			}
			if isProviderStatus(err, allowed...) {
				err = nil
			}
			return status, err
		}
		if method != "GET" || !all.IsValid() {
			return status, errors.New("DDNS: неполный ответ API; пагинация не поддержана для этого ресурса")
		}
		nextURL, err := origin.Parse(next)
		if err != nil || nextURL.Scheme != origin.Scheme || nextURL.Host != origin.Host || nextURL.User != nil || nextURL.Path != origin.Path || nextURL.Fragment != "" {
			return status, errors.New("DDNS: небезопасная ссылка страницы API")
		}
		baseURL, _ := url.Parse(base)
		path = strings.TrimPrefix(nextURL.EscapedPath(), baseURL.EscapedPath())
		if nextURL.RawQuery != "" {
			path += "?" + nextURL.RawQuery
		}
		reflect.ValueOf(result).Elem().Set(reflect.MakeSlice(all.Type(), 0, 0))
	}
	return 0, errors.New("DDNS: превышено число страниц API; состояние неизвестно")
}
