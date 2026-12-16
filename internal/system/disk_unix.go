//go:build linux || darwin

package system

import "syscall"

// diskUsage mide el espacio libre y total del sistema de archivos donde está path. El libre es
// el que puede usar un proceso sin privilegios (el usuario del servicio).
func diskUsage(path string) Disk {
	result := Disk{Path: path}
	if path == "" {
		result.Problem = "KONTO_DATA_DIR no está configurado."
		return result
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		result.Problem = "No se pudo medir el espacio: la carpeta no existe o no se puede leer."
		return result
	}
	blockSize := uint64(stat.Bsize)
	result.FreeBytes = uint64(stat.Bavail) * blockSize
	result.TotalBytes = uint64(stat.Blocks) * blockSize
	return result
}
