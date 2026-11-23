package facts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// ProductionProfile contains registered direction presets, never executable input.
// Its identity is the enclosing immutable skill version and Key.
type ProductionProfile struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Visual   string `json:"visual"`
	Motion   string `json:"motion"`
	Captions string `json:"captions"`
	Audio    string `json:"audio"`
	Rhythm   string `json:"rhythm"`
	Quality  string `json:"quality"`
}

func (p *ProductionProfile) UnmarshalJSON(raw []byte) error {
	type plain ProductionProfile
	var value plain
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&value); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("invalid profile JSON")
	}
	*p = ProductionProfile(value)
	return nil
}
