package winres

import "icontext/internal/appinfo"

type Artifact struct {
	Path string
	Data []byte
}

// Artifacts is the deterministic source for every checked-in icon and resource.
func Artifacts() ([]Artifact, error) {
	images, err := appImages()
	if err != nil {
		return nil, err
	}
	icon, err := ICO(images)
	if err != nil {
		return nil, err
	}
	result := []Artifact{{"internal/gui/icons/app.ico", icon}}
	for _, app := range []struct{ name, description string }{
		{"icontext-server", "IContext Server"},
		{"icontext-client", "IContext Client"},
	} {
		object, err := appObject(images, app.description, app.name+".exe", appinfo.Version)
		if err != nil {
			return nil, err
		}
		result = append(result, Artifact{"cmd/" + app.name + "/rsrc_windows_amd64.syso", object})
	}
	return appendTrayArtifacts(result)
}

func appendTrayArtifacts(result []Artifact) ([]Artifact, error) {
	for _, state := range TrayStates() {
		images, err := trayImages(state)
		if err != nil {
			return nil, err
		}
		icon, err := ICO(images)
		if err != nil {
			return nil, err
		}
		result = append(result, Artifact{"internal/gui/icons/" + state.Name + ".ico", icon})
	}
	return result, nil
}

func trayImages(state TrayState) ([]IconImage, error) {
	var images []IconImage
	for _, size := range TraySizes() {
		img, err := TrayImage(size, state.Color)
		if err != nil {
			return nil, err
		}
		data, err := encodePNG(img)
		if err != nil {
			return nil, err
		}
		images = append(images, IconImage{size, data})
	}
	return images, nil
}
