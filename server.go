package main

import (
	"html/template"
	"log"

	srvConfig "github.com/CHESSComputing/golib/config"
	server "github.com/CHESSComputing/golib/server"
	"github.com/gin-gonic/gin"
)

// Verbose defines verbosity level
var Verbose int

// helper function to setup our router
func setupRouter() *gin.Engine {
	auth := false
	if srvConfig.Config.VoiceTemplateService.AuthMode {
		auth = true
	}
	log.Printf("VoiceTemplateService auth mode: %v", auth)
	routes := []server.Route{
		{Method: "GET", Path: "/", Handler: indexHandler, Authorized: auth},
		{Method: "GET", Path: "/create", Handler: createHandler, Authorized: auth},
		{Method: "GET", Path: "/api/template", Handler: apiTemplateHandler, Authorized: auth},
		{Method: "GET", Path: "/api/sessions/:id", Handler: getSessionHandler, Authorized: auth},
		{Method: "POST", Path: "/api/sessions/:id/answers", Handler: answerHandler, Authorized: auth},
		{Method: "POST", Path: "/api/sessions/:id/record", Handler: recordHandler, Authorized: auth},
	}
	r := server.Router(routes, nil, "static", srvConfig.Config.VoiceTemplateService.WebServer)
	r.SetHTMLTemplate(template.Must(template.ParseFS(webFS, "static/html/*.html")))
	return r
}

// Server defines our HTTP server
func Server() {
	// init Verbose
	Verbose = srvConfig.Config.VoiceTemplateService.WebServer.Verbose

	// setup web router and start the service
	r := setupRouter()
	webServer := srvConfig.Config.VoiceTemplateService.WebServer
	server.StartServer(r, webServer)
}
