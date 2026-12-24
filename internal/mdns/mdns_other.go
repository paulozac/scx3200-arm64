//go:build !windows

package mdns

import (
	"context"
	"errors"
	"time"
)

var errWindows = errors.New("Windows only")

func Register(Service) (func(), error) { return nil, errWindows }

func Visible(context.Context, Service, time.Duration) (bool, error) { return false, errWindows }
