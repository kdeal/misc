package watcher

import (
	"net/http"

	"github.com/kdeal/misc/k3s-deploy/internal/deploy"
)

type config struct {
	deploy.Config
	dest   string
	client *http.Client
}
