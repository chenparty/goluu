package handler

import (
	"net/http"
	"strings"

	"github.com/chenparty/goluu"

	"{{module}}/internal/model"
)

// Register 注册应用的全部 HTTP 路由。
func Register(mux *http.ServeMux, greetingPrefix string) {
	mux.HandleFunc("POST /greet", func(w http.ResponseWriter, r *http.Request) {
		in, err := goluu.DecodeJSON[model.GreetRequest](w, r)
		if err != nil {
			goluu.ErrorFrom(w, r, err)
			return
		}
		name := strings.TrimSpace(in.Name)
		if name == "" {
			goluu.ErrorFrom(w, r, goluu.BadRequest("name is required"))
			return
		}
		goluu.JSON(w, http.StatusOK, model.GreetResponse{
			Message: greetingPrefix + name,
		})
	})
}
