// Package bootid identifica el arranque actual del sistema operativo. Lo
// recibido de otros dispositivos se marca con este id y se purga en un
// arranque posterior (ADR 0004): sobrevive a reinicios de Posta, no a
// reinicios del ordenador.
package bootid

import "time"

// Current devuelve el id del arranque actual.
func Current() (string, error) { return current() }

// fromBootTime convierte la hora de arranque en un id estable. Se redondea
// al minuto para absorber la imprecisión de calcularla desde el tiempo
// encendido.
//
//nolint:unparam // el prefijo varía por sistema (darwin-, windows-); en el análisis de Linux solo lo usan los tests.
func fromBootTime(prefix string, boot time.Time) string {
	return prefix + boot.UTC().Truncate(time.Minute).Format("20060102T1504Z")
}
