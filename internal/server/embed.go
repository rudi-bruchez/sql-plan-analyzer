package server

import "embed"

// distFS holds the committed Vite build (spec 11.4). all: keeps the files
// whose name starts with _ or ., which bundlers emit and a plain pattern
// would leave out without a word.
//
//go:embed all:dist
var distFS embed.FS
