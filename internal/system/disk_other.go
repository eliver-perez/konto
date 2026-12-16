//go:build !linux && !darwin

package system

// diskUsage no sabe medir el espacio fuera de Linux y macOS, que son donde corre Konto.
func diskUsage(path string) Disk {
	return Disk{Path: path, Problem: "No se sabe medir el espacio en este sistema operativo."}
}
