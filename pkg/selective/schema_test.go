package selective

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/ghodss/yaml"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v5"
	"github.com/stretchr/testify/require"
)

const schemaPath = "../../schemas/v1.0.yml"

// strictSchema is spc's schemas/v1.0.yml as it is.
func strictSchema(t *testing.T) *jsonschema.Schema {
	return compileSchema(t, func(map[string]interface{}) {})
}

// relaxedSchema is schemas/v1.0.yml with two gaps closed where the schema is
// older than what Semaphore accepts today: it has no top-level after_pipeline,
// and it caps blocks at 100. Real pipelines such as the semaphore_compiled.yml
// fixture (167 blocks, after_pipeline) need both. The transform itself never
// adds blocks or after_pipeline. (The contract only requires output that
// Semaphore's own pipeline validation accepts.)
func relaxedSchema(t *testing.T) *jsonschema.Schema {
	return compileSchema(t, func(schema map[string]interface{}) {
		properties := schema["properties"].(map[string]interface{})
		properties["after_pipeline"] = map[string]interface{}{"type": "object"}
		delete(properties["blocks"].(map[string]interface{}), "maxItems")
	})
}

func compileSchema(t *testing.T, adjust func(map[string]interface{})) *jsonschema.Schema {
	t.Helper()

	data, err := os.ReadFile(schemaPath)
	require.NoError(t, err)

	jsonData, err := yaml.YAMLToJSON(data)
	require.NoError(t, err)

	schema := map[string]interface{}{}
	require.NoError(t, json.Unmarshal(jsonData, &schema))
	adjust(schema)

	jsonData, err = json.Marshal(schema)
	require.NoError(t, err)

	compiler := jsonschema.NewCompiler()
	compiler.Draft = jsonschema.Draft4
	require.NoError(t, compiler.AddResource("v1.0.json", bytes.NewReader(jsonData)))

	compiled, err := compiler.Compile("v1.0.json")
	require.NoError(t, err)

	return compiled
}

func validateYAML(t *testing.T, schema *jsonschema.Schema, data []byte) error {
	t.Helper()

	jsonData, err := yaml.YAMLToJSON(data)
	require.NoError(t, err)

	decoder := json.NewDecoder(strings.NewReader(string(jsonData)))
	decoder.UseNumber()

	var doc interface{}
	require.NoError(t, decoder.Decode(&doc))

	return schema.Validate(doc)
}
