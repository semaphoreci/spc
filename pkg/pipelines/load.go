package pipelines

import (
	"io/ioutil"

	gabs "github.com/Jeffail/gabs/v2"
	"github.com/ghodss/yaml"
)

func LoadFromFile(path string) (*Pipeline, error) {
	// #nosec
	data, err := ioutil.ReadFile(path)
	if err != nil {
		return nil, err
	}

	ppl, err := LoadFromYAML(data)
	if err != nil {
		return nil, err
	}

	ppl.yamlPath = path

	return ppl, nil
}

// LoadFromYAML parses pipeline YAML that is already in memory. It is used by
// transforms such as `spc selective apply` that read and write whole files.
func LoadFromYAML(data []byte) (*Pipeline, error) {
	jsonData, err := yaml.YAMLToJSON(data)
	if err != nil {
		return nil, err
	}

	raw, err := gabs.ParseJSON(jsonData)
	if err != nil {
		return nil, err
	}

	return &Pipeline{raw: raw}, nil
}
