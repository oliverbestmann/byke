package byke2d

import (
	"testing"

	"github.com/oliverbestmann/byke"
)

// The grading code is only part of the shader if a camera uses it.
func TestTonemappingShaderCompilesWithColorGrading(t *testing.T) {
	var app byke.App
	pluginShader(&app)

	shaders := app.World().RequireResourceOf[Shaders]()

	var values ShaderValues
	values.Set("TONEMAP_METHOD_NONE", true)
	values.Set("HUE_ROTATE", true)
	values.Set("WHITE_BALANCE", true)
	values.Set("SECTIONAL_COLOR_GRADING", true)

	if _, err := shaders.Compile("Tonemapping", tonemappingShader, values); err != nil {
		t.Fatal(err)
	}
}
