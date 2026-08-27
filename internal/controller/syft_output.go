package controller

import (
	"encoding/json"

	sbomv1alpha1 "github.com/obpits/sbom-operator/api/v1alpha1"
)

type syftDocument struct {
	Artifacts []struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Type    string `json:"type"`
	} `json:"artifacts"`
}

// parseSyftOutput decodes raw syft-json output into PackageInfo entries.
func parseSyftOutput(data []byte) ([]sbomv1alpha1.PackageInfo, error) {
	var doc syftDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}

	packages := make([]sbomv1alpha1.PackageInfo, 0, len(doc.Artifacts))
	for _, artifact := range doc.Artifacts {
		packages = append(packages, sbomv1alpha1.PackageInfo{
			Name:    artifact.Name,
			Version: artifact.Version,
			Type:    artifact.Type,
		})
	}

	return packages, nil
}
