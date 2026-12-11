package main

import (
	_ "embed"
	"strings"
)

//go:embed web/login.html
var loginHTML string

//go:embed web/login.css
var loginCSS string

//go:embed web/login.js
var loginJS string

//go:embed web/i18n.js
var i18nJS string

//go:embed web/theme.js
var themeJS string

// Keep the resource self-contained: OMC serves this HTML and injects its fetch shim.
var loginPage = strings.NewReplacer(
	`<link rel="stylesheet" href="login.css">`, "<style>"+loginCSS+"</style>",
	`<script src="i18n.js" defer></script>`, "<script>"+i18nJS+"</script>",
	`<script src="login.js" defer></script>`, "<script>"+themeJS+"\n"+loginJS+"</script>",
).Replace(loginHTML)
