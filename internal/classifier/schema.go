package classifier

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

var assessmentSchema = []byte(`{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["riskLevel", "userAuthorization", "outcome", "rationale"],
  "properties": {
    "riskLevel": {
      "type": "string",
      "enum": ["low", "medium", "high", "critical"]
    },
    "userAuthorization": {
      "type": "string",
      "enum": ["unknown", "low", "medium", "high"]
    },
    "outcome": {
      "type": "string",
      "enum": ["allow", "deny"]
    },
    "rationale": {
      "type": "string",
      "minLength": 1,
      "maxLength": 1000
    }
  }
}`)

var (
	compiledAssessmentSchema *jsonschema.Schema
	assessmentSchemaErr      error
	assessmentSchemaOnce     sync.Once
)

func AssessmentJSONSchema() []byte {
	return bytes.Clone(assessmentSchema)
}

func ValidateAssessment(value any) (Assessment, error) {
	normalized, err := normalize(value)
	if err != nil {
		return Assessment{}, err
	}
	if err := getAssessmentSchema().Validate(normalized); err != nil {
		return Assessment{}, fmt.Errorf("validate classifier assessment: %w", err)
	}

	encoded, err := json.Marshal(normalized)
	if err != nil {
		return Assessment{}, fmt.Errorf("encode classifier assessment: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var assessment Assessment
	if err := decoder.Decode(&assessment); err != nil {
		return Assessment{}, fmt.Errorf("decode classifier assessment: %w", err)
	}
	return assessment, nil
}

func getAssessmentSchema() *jsonschema.Schema {
	assessmentSchemaOnce.Do(func() {
		compiler := jsonschema.NewCompiler()
		document, err := jsonschema.UnmarshalJSON(bytes.NewReader(assessmentSchema))
		if err != nil {
			assessmentSchemaErr = err
			return
		}
		if err := compiler.AddResource("classifier-assessment.json", document); err != nil {
			assessmentSchemaErr = err
			return
		}
		compiledAssessmentSchema, assessmentSchemaErr = compiler.Compile("classifier-assessment.json")
	})
	if assessmentSchemaErr != nil {
		panic(assessmentSchemaErr)
	}
	return compiledAssessmentSchema
}

func normalize(value any) (any, error) {
	switch typed := value.(type) {
	case []byte:
		var normalized any
		if err := json.Unmarshal(typed, &normalized); err != nil {
			return nil, fmt.Errorf("decode classifier assessment: %w", err)
		}
		return normalized, nil
	case string:
		return normalize([]byte(typed))
	default:
		return value, nil
	}
}
