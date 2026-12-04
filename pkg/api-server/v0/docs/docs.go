// Package docs holds the module API's swagger docs. This placeholder lets
// the module compile before they are generated, and documents no paths:
// run 'mage dev:generateSwaggerDocs' to replace it with docs describing the
// module's API.
package docs

import swag "github.com/swaggo/swag"

// SwaggerInfo holds the module API's swagger document.
var SwaggerInfo = &swag.Spec{
	Description:      "API server for the Threeport Nuxt module.",
	InfoInstanceName: "swagger",
	SwaggerTemplate:  "{\"info\":{\"description\":\"API server for the Threeport Nuxt module.\",\"title\":\"Nuxt Threeport API\"},\"paths\":{},\"swagger\":\"2.0\"}",
	Title:            "Nuxt Threeport API",
}

func init() {
	swag.Register(SwaggerInfo.InstanceName(), SwaggerInfo)
}
