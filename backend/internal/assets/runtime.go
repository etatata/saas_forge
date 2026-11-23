package assets

import (
	"errors"
	"net"
	"net/url"
	"os"
)

// Development assets have their own explicit switch; profile storage never enables them.
func OpenFromEnv(config Config) (*Service, error) {
	mode, dir, image := os.Getenv("ASSET_DEV_MODE"), os.Getenv("DEV_ASSET_DIR"), os.Getenv("DEV_MEDIA_IMAGE")
	if mode == "" && dir == "" && image == "" {
		return nil, nil
	}
	if mode != "true" || dir == "" || !imageID.MatchString(image) || config.Transactions == nil {
		return nil, errors.New("local asset validation requires explicit mode, private directory, fixed image and identity")
	}
	origin, e := url.Parse(config.MerchantOrigin)
	if e != nil {
		return nil, errors.New("invalid development origin")
	}
	host := origin.Hostname()
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, errors.New("local asset validation requires a loopback merchant origin")
	}
	store, e := NewLocalStore(dir)
	if e != nil {
		return nil, e
	}
	return New(config, store, DockerValidator{Image: image}, nil), nil
}
