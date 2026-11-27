package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestWebPrefixRemainsAttributeValue(t *testing.T) {
	const prefix = `/admin"><img src=x onerror=alert(1)>&'`
	for _, page := range []string{"admin/auth.html", "admin/vue.html"} {
		t.Run(page, func(t *testing.T) {
			app := &App{webPrefix: prefix}
			response := httptest.NewRecorder()
			app.serveWebFile(response, page)
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d", response.Code)
			}
			doc, err := html.Parse(strings.NewReader(response.Body.String()))
			if err != nil {
				t.Fatal(err)
			}
			found := 0
			var visit func(*html.Node)
			visit = func(n *html.Node) {
				if n.Type == html.ElementNode {
					if n.Data == "img" {
						t.Error("prefix created an HTML element")
					}
					for _, attr := range n.Attr {
						if attr.Key == "onerror" {
							t.Error("prefix created an event handler")
						}
						if attr.Key == "data-web-prefix" {
							found++
							if attr.Val != prefix {
								t.Errorf("prefix = %q", attr.Val)
							}
						}
						if attr.Key == "href" || (n.Data == "script" && attr.Key == "src") {
							found++
							if !strings.HasPrefix(attr.Val, prefix+"/assets/vue/") {
								t.Errorf("asset URL = %q", attr.Val)
							}
						}
					}
				}
				for child := n.FirstChild; child != nil; child = child.NextSibling {
					visit(child)
				}
			}
			visit(doc)
			if found != 3 {
				t.Errorf("checked %d attributes, want 3", found)
			}
		})
	}
}
