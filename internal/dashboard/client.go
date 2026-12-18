package dashboard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const clientTimeout = 3 * time.Second

// ErrNotServing says no dashboard answers on the port, as when kow run is not running.
var ErrNotServing = errors.New("no dashboard answers on this port")

// LoginURL is the link that logs a browser in to the dashboard on the port.
func LoginURL(port int, token string) string {
	return BaseURL(port) + "/?" + url.Values{tokenQueryParam: {token}}.Encode()
}

func BaseURL(port int) string {
	return "http://127.0.0.1:" + strconv.Itoa(port)
}

// Ping asks the dashboard on the port whether it takes the token.
func Ping(ctx context.Context, port int, token string) error {
	return call(ctx, http.MethodGet, port, "/api/health", token)
}

// NotifyTokenRotated tells the dashboard on the port to take the token now stored in the Kowalski home.
func NotifyTokenRotated(ctx context.Context, port int, token string) error {
	return call(ctx, http.MethodPost, port, ReloadTokenPath, token)
}

func call(ctx context.Context, method string, port int, path, token string) error {
	ctx, cancel := context.WithTimeout(ctx, clientTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, BaseURL(port)+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", bearerPrefix+token)
	request.Header.Set("Origin", BaseURL(port))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotServing, err)
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("dashboard answered %s", response.Status)
	}
	return nil
}
