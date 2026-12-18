package appproject

import _ "embed"

// BridgeFilename is the framework-agnostic App bridge scaffold written by
// `levier app init --template fastapi-bridge`.
const BridgeFilename = "levier_bridge.py"

//go:embed bridge_template.py
var BridgeTemplate string
