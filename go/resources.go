package main

import (
	_ "embed"
	"encoding/base64"
	"net/http"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

const pluginID = "omc-factory-oauth"
const pluginName = "OMC Factory OAuth"
const resourcePrefix = "/v0/resource/plugins/" + pluginID

//go:embed assets/logo.png
var pluginLogoPNG []byte

//go:embed assets/factory.svg
var factoryLogo []byte

//go:embed assets/omc.json
var omcDescriptor []byte

var pluginLogo = "data:image/png;base64," + base64.StdEncoding.EncodeToString(pluginLogoPNG)
var providerLogo = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(factoryLogo)

func publicResource(r pluginapi.ManagementRequest) (pluginapi.ManagementResponse, bool) {
	if r.Method != http.MethodGet {
		return pluginapi.ManagementResponse{}, false
	}
	var body []byte
	var contentType, cache string
	switch r.Path {
	case resourcePrefix + "/logo.png":
		body, contentType, cache = pluginLogoPNG, "image/png", "public, max-age=86400"
	case resourcePrefix + "/factory.svg":
		body, contentType, cache = factoryLogo, "image/svg+xml", "public, max-age=86400"
	case resourcePrefix + "/omc.json":
		body, contentType, cache = omcDescriptor, "application/json; charset=utf-8", "no-cache"
	default:
		return pluginapi.ManagementResponse{}, false
	}
	return pluginapi.ManagementResponse{StatusCode: http.StatusOK, Headers: http.Header{
		"Content-Type": {contentType}, "Cache-Control": {cache},
		"X-Content-Type-Options": {"nosniff"},
	}, Body: body}, true
}
