package clientapp

import (
	"time"

	"icontext/internal/pathsel"
)

func (app *App) sampleRTT(connection pathsel.Status) []float64 {
	if connection.RTT > 0 && (connection.Path == pathsel.PathLAN || connection.Path == pathsel.PathRelay) {
		if len(app.rttSamplesMS) == 60 {
			copy(app.rttSamplesMS, app.rttSamplesMS[1:])
			app.rttSamplesMS = app.rttSamplesMS[:59]
		}
		app.rttSamplesMS = append(app.rttSamplesMS, float64(connection.RTT)/float64(time.Millisecond))
	}
	return append([]float64{}, app.rttSamplesMS...)
}
