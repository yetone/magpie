package artifact

import "golang.org/x/sys/windows/registry"

// machineID names this computer: the id Windows was installed with, which a
// copy of magpie's folder on another one doesn't carry. "" when it can't be
// read.
func machineID() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return ""
	}
	defer k.Close()
	id, _, err := k.GetStringValue("MachineGuid")
	if err != nil {
		return ""
	}
	return id
}
