package java

import (
	"encoding/xml"
	"path"
	"strings"
)

const manifest = "pom.xml"

func (Language) IsManifest(file string) bool {
	return path.Base(file) == manifest
}

type artifact struct {
	Group   string `xml:"groupId"`
	Name    string `xml:"artifactId"`
	Version string `xml:"version"`
	Scope   string `xml:"scope"`
}

// Dependencies reads a pom.xml's dependencies, managed ones and parent, each
// as group:name with its scope when it has one. A version kept in the file's
// properties is looked up there. One the file doesn't give is empty.
func (Language) Dependencies(src []byte) map[string]string {
	var project struct {
		Parent     artifact `xml:"parent"`
		Properties struct {
			List []struct {
				XMLName xml.Name
				Value   string `xml:",chardata"`
			} `xml:",any"`
		} `xml:"properties"`
		Dependencies []artifact `xml:"dependencies>dependency"`
		Managed      []artifact `xml:"dependencyManagement>dependencies>dependency"`
	}
	if xml.Unmarshal(src, &project) != nil {
		return nil
	}
	properties := map[string]string{}
	for _, p := range project.Properties.List {
		properties["${"+p.XMLName.Local+"}"] = strings.TrimSpace(p.Value)
	}
	out := map[string]string{}
	add := func(a artifact, scope string) {
		if a.Name == "" {
			return
		}
		key := strings.TrimSpace(a.Group) + ":" + strings.TrimSpace(a.Name)
		if scope != "" {
			key += " (" + scope + ")"
		}
		version := strings.TrimSpace(a.Version)
		if value, ok := properties[version]; ok {
			version = value
		}
		out[key] = version
	}
	add(project.Parent, "parent")
	for _, d := range project.Managed {
		add(d, "managed")
	}
	for _, d := range project.Dependencies {
		add(d, strings.TrimSpace(d.Scope))
	}
	return out
}
