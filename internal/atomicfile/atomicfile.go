// Package atomicfile escribe archivos de forma atómica: primero a un temporal
// con nombre único en la misma carpeta y luego lo renombra. Dos instancias de
// Batuta escribiendo a la vez no se pisan el temporal, y nadie lee un archivo
// a medias.
package atomicfile

import (
	"os"
	"path/filepath"
)

// Write escribe data en path con permisos perm.
func Write(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp, perm)
	}
	if werr == nil {
		werr = os.Rename(tmp, path)
	}
	if werr != nil {
		_ = os.Remove(tmp)
	}
	return werr
}
