// Command appicon creates the Windows icon resources for the desktop build.
package main

import (
	"bytes"
	"log"
	"os"

	"github.com/tc-hib/winres"
)

func main() {
	data, err := os.ReadFile("assets/mihomolens.ico")
	if err != nil {
		log.Fatal(err)
	}
	icon, err := winres.LoadICO(bytes.NewReader(data))
	if err != nil {
		log.Fatal(err)
	}
	// Wails loads group 3 for the caption and IDI_APPLICATION for the window
	// class. Both groups refer to the same set of size-specific image data.
	const appIcon, classIcon winres.ID = 3, 32512
	var resources winres.ResourceSet
	if err := resources.SetIcon(appIcon, icon); err != nil {
		log.Fatal(err)
	}
	group := resources.Get(winres.RT_GROUP_ICON, appIcon, winres.LCIDNeutral)
	if err := resources.Set(winres.RT_GROUP_ICON, classIcon, winres.LCIDNeutral, group); err != nil {
		log.Fatal(err)
	}
	var obj bytes.Buffer
	if err := resources.WriteObject(&obj, winres.ArchAMD64); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("icon_windows_amd64.syso", obj.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
}
