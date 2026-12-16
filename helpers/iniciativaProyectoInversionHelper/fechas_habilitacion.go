package iniciativaProyectoInversionHelper

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Planeación habilita las fechas de formulación por unidad (PUT /fechas-formulacion) y consulta las
// de una unidad (GET /fechas-formulacion). Cada unidad queda en un solo registro activo: lo último
// que se guarda es lo que vale, y es el mismo registro que se usa para habilitar o cerrar la
// formulación (ver fechas.go).

// SolicitudFechasFormulacion es lo que envía Planeación para habilitar un rango de fechas a unas
// unidades. El usuario del Actor queda como quien las habilitó.
type SolicitudFechasFormulacion struct {
	Actor
	FechaInicio string          `json:"fecha_inicio"`
	FechaFin    string          `json:"fecha_fin"`
	Unidades    []UnidadInteres `json:"unidades"`
}

// FechasFormulacion son las fechas del registro que rige a una unidad. Encontrado es false si la
// unidad no está en ningún registro activo.
type FechasFormulacion struct {
	Encontrado  bool   `json:"encontrado"`
	FechaInicio string `json:"fecha_inicio,omitempty"`
	FechaFin    string `json:"fecha_fin,omitempty"`
}

// HabilitarFechas deja a las unidades de la solicitud solo en el registro con ese rango: se les quita
// a los demás registros y se agregan al que ya tenga esas fechas, o a uno nuevo. Primero escribe el
// registro que queda con las unidades y después los demás, para que una falla a mitad de camino no
// deje unidades sin fechas. Devuelve los registros escritos. Las habilita solo la OAP (un rol de su
// carril); a los demás les responde 403.
func (s *Servicio) HabilitarFechas(solicitud SolicitudFechasFormulacion) ([]PeriodoFormulacion, error) {
	q, err := s.solicitante(solicitud.Actor)
	if err != nil {
		return nil, err
	}
	if CarrilOAP.rolEn(q.Roles) == "" {
		return nil, errorProhibido("Solo la Oficina Asesora de Planeación habilita las fechas de formulación.").
			conDetalle("el usuario %s con roles %v no es de la OAP", q.Usuario, q.Roles)
	}
	inicio, fin, err := rangoDeFechas(solicitud.FechaInicio, solicitud.FechaFin)
	if err != nil {
		return nil, err
	}
	seleccion, err := unidadesDeSolicitud(solicitud.Unidades)
	if err != nil {
		return nil, err
	}
	tipo, err := s.sistema.TipoSeguimientoFormulacion()
	if err != nil {
		return nil, err
	}
	periodos, err := s.repo.PeriodosActivos(tipo.ID)
	if err != nil {
		return nil, err
	}
	actualizar, crear, err := repartirUnidades(periodos, seleccion, inicio, fin)
	if err != nil {
		return nil, registroDeFechasMalFormado(err)
	}

	escritos := []PeriodoFormulacion{}
	if crear != nil {
		crear.TipoSeguimientoID = tipo.ID
		crear.UsuarioModificacion = q.Usuario
		creado, err := s.repo.CrearPeriodo(*crear)
		if err != nil {
			return nil, err
		}
		escritos = append(escritos, *creado)
	}
	for _, periodo := range actualizar {
		periodo.UsuarioModificacion = q.Usuario
		actualizado, err := s.repo.ActualizarPeriodo(periodo)
		if err != nil {
			return nil, err
		}
		escritos = append(escritos, *actualizado)
	}
	return escritos, nil
}

// FechasDeUnidad devuelve las fechas del registro que rige a la dependencia.
func (s *Servicio) FechasDeUnidad(dependenciaID string) (*FechasFormulacion, error) {
	dependenciaID = strings.TrimSpace(dependenciaID)
	if dependenciaID == "" {
		return nil, errorSolicitud("Seleccione la unidad.")
	}
	periodos, err := s.periodosFormulacion()
	if err != nil {
		return nil, err
	}
	periodo, err := periodoQueRige(periodos, dependenciaID)
	if err != nil {
		return nil, registroDeFechasMalFormado(err)
	}
	if periodo == nil {
		return &FechasFormulacion{Encontrado: false}, nil
	}
	return &FechasFormulacion{Encontrado: true, FechaInicio: periodo.FechaInicio, FechaFin: periodo.FechaFin}, nil
}

// rangoDeFechas lee las fechas de la solicitud y exige que el inicio no sea posterior al fin.
func rangoDeFechas(textoInicio, textoFin string) (time.Time, time.Time, error) {
	inicio, errInicio := fechaDeSolicitud(textoInicio)
	fin, errFin := fechaDeSolicitud(textoFin)
	if errInicio != nil || errFin != nil {
		return time.Time{}, time.Time{}, errorSolicitud("Escriba la fecha de inicio y la de fin.")
	}
	if diaUTC(inicio).After(diaUTC(fin)) {
		return time.Time{}, time.Time{}, errorSolicitud("La fecha de inicio no puede ser posterior a la de fin.")
	}
	return inicio, fin, nil
}

// fechaDeSolicitud lee una fecha RFC 3339 (como la envía el cliente) o AAAA-MM-DD.
func fechaDeSolicitud(valor string) (time.Time, error) {
	valor = strings.TrimSpace(valor)
	if fecha, err := time.Parse(time.RFC3339, valor); err == nil {
		return fecha, nil
	}
	return time.Parse("2006-01-02", valor)
}

// unidadesDeSolicitud exige al menos una unidad, cada una con el Id numérico de su dependencia.
func unidadesDeSolicitud(unidades []UnidadInteres) ([]UnidadInteres, error) {
	if len(unidades) == 0 {
		return nil, errorSolicitud("Seleccione al menos una unidad.")
	}
	for _, unidad := range unidades {
		if id, err := strconv.Atoi(string(unidad.ID)); err != nil || id <= 0 {
			return nil, errorFormatoSolicitud("el Id de cada unidad debe ser el número de su dependencia; llegó %q (%s)", unidad.ID, unidad.Nombre)
		}
	}
	return unidades, nil
}

// repartirUnidades calcula qué escribir para que las unidades de la selección queden solo en el
// periodo con el rango [inicio, fin]. El destino es el primer periodo con las mismas fechas,
// comparando por día. A los demás se les quitan las unidades de la selección y, si quedan sin
// unidades, se inactivan. Las unidades se comparan solo por Id.
//
// Devuelve los periodos que cambiaron, con el destino de primero, y, si no hay destino, el periodo a
// crear, con las fechas, las unidades, planes_interes y activo (quien llama completa
// tipo_seguimiento_id y usuario_modificacion). Los periodos recibidos no cambian.
func repartirUnidades(periodos []PeriodoFormulacion, seleccion []UnidadInteres, inicio, fin time.Time) ([]PeriodoFormulacion, *PeriodoFormulacion, error) {
	seleccion = unidadesSinRepetir(seleccion)
	seleccionadas := make(map[IDUnidad]bool, len(seleccion))
	for _, unidad := range seleccion {
		seleccionadas[unidad.ID] = true
	}

	actualizar := []PeriodoFormulacion{}
	var crear *PeriodoFormulacion
	destino := -1
	for i, periodo := range periodos {
		if mismoRango(periodo, inicio, fin) {
			destino = i
			break
		}
	}
	if destino >= 0 {
		periodo := periodos[destino]
		actuales, err := periodo.unidades()
		if err != nil {
			return nil, nil, err
		}
		combinadas := unidadesSinRepetir(append(append([]UnidadInteres{}, actuales...), seleccion...))
		if !mismosIDs(actuales, combinadas) {
			periodo.UnidadesInteres = textoUnidades(combinadas)
			actualizar = append(actualizar, periodo)
		}
	} else {
		crear = &PeriodoFormulacion{
			FechaInicio:     inicio.Format(time.RFC3339Nano),
			FechaFin:        fin.Format(time.RFC3339Nano),
			UnidadesInteres: textoUnidades(seleccion),
			PlanesInteres:   "[]",
			Activo:          true,
		}
	}

	for i, periodo := range periodos {
		if i == destino {
			continue
		}
		actuales, err := periodo.unidades()
		if err != nil {
			return nil, nil, err
		}
		restantes := make([]UnidadInteres, 0, len(actuales))
		for _, unidad := range actuales {
			if !seleccionadas[unidad.ID] {
				restantes = append(restantes, unidad)
			}
		}
		if len(restantes) == len(actuales) {
			continue
		}
		periodo.UnidadesInteres = textoUnidades(restantes)
		if len(restantes) == 0 {
			periodo.Activo = false
		}
		actualizar = append(actualizar, periodo)
	}
	return actualizar, crear, nil
}

// mismoRango indica si el periodo tiene las mismas fechas de inicio y fin, comparando por día.
func mismoRango(periodo PeriodoFormulacion, inicio, fin time.Time) bool {
	inicioPeriodo, errInicio := diaGuardado(periodo.FechaInicio, time.UTC)
	finPeriodo, errFin := diaGuardado(periodo.FechaFin, time.UTC)
	if errInicio != nil || errFin != nil {
		return false
	}
	return inicioPeriodo.Equal(diaUTC(inicio)) && finPeriodo.Equal(diaUTC(fin))
}

// diaUTC devuelve la medianoche UTC del día de t en UTC, que es el día que se guarda en el crud.
func diaUTC(t time.Time) time.Time {
	utc := t.UTC()
	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
}

// unidadesSinRepetir devuelve las unidades sin Ids repetidos, en el orden en que aparecen.
func unidadesSinRepetir(unidades []UnidadInteres) []UnidadInteres {
	vistas := make(map[IDUnidad]bool, len(unidades))
	resultado := make([]UnidadInteres, 0, len(unidades))
	for _, unidad := range unidades {
		if vistas[unidad.ID] {
			continue
		}
		vistas[unidad.ID] = true
		resultado = append(resultado, unidad)
	}
	return resultado
}

func mismosIDs(a, b []UnidadInteres) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID {
			return false
		}
	}
	return true
}

// textoUnidades convierte las unidades al texto JSON de unidades_interes, solo con Id y Nombre.
func textoUnidades(unidades []UnidadInteres) string {
	texto, _ := json.Marshal(unidades) // Id y Nombre siempre se pueden convertir a JSON
	return string(texto)
}
