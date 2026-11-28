package subscriptions

import (
	"encoding/json"
	"gopkg.in/yaml.v3"
)

// Group exports combine structured documents before serializing the result.
func (e *Export) setDocument(document any, contentType string) error {
	e.document, e.ContentType = document, contentType
	if e.deferSerialization {
		return nil
	}
	return e.serializeDocument()
}

func (e *Export) serializeDocument() error {
	if e.document == nil {
		return nil
	}
	var b []byte
	var err error
	if e.ContentType == "application/yaml" {
		b, err = yaml.Marshal(e.document)
	} else {
		b, err = json.MarshalIndent(e.document, "", "  ")
	}
	if err != nil {
		return err
	}
	e.Body = string(b)
	return nil
}
