package iniciativaProyectoInversionHelper

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/astaxie/beego/logs"
)

// Las iniciativas se trabajan solo en las fechas que Planeación habilita para cada unidad: los
// registros activos del tipo de seguimiento FIPI_SP en periodo_seguimiento (ver documentacion/iniciativa-proyecto-inversion.md).
// Fuera de ellas nadie hace nada, ni el Jefe ni la OAP: no se crean iniciativas, no se guardan
// submódulos ni se suben anexos, no se publican observaciones ni veredictos y no cambia el estado.
// Todo queda congelado y solo se consulta; para seguir, Planeación amplía las fechas.
//
// Cuenta la unidad de la iniciativa (dependencia_id), no la de quien la abre. Las fechas no son de
// una vigencia: rige el registro más reciente que tenga esa unidad (ver periodoQueRige). Las fechas
// se habilitan y se consultan en fechas_habilitacion.go.

// mensajeFueraDeFechas es lo que ve el usuario cuando intenta actuar fuera de las fechas.
const mensajeFueraDeFechas = "La formulación de iniciativas no está habilitada para la unidad de esta iniciativa en estas fechas."

// zonaBogota es la zona con la que se comparan por día las fechas de formulación.
var zonaBogota = time.FixedZone("COT", -5*60*60)

// PeriodoFormulacion es un registro de fechas de formulación de iniciativas: un documento de
// periodo_seguimiento con el tipo de seguimiento FIPI_SP. Tiene un rango de días y las unidades que
// lo tienen, en UnidadesInteres (texto JSON con [{ "Id", "Nombre" }]). Los registros guardados con
// una vigencia traen PeriodoID; los nuevos van sin ella.
type PeriodoFormulacion struct {
	ID                  string `json:"_id,omitempty"`
	TipoSeguimientoID   string `json:"tipo_seguimiento_id"`
	FechaInicio         string `json:"fecha_inicio"`
	FechaFin            string `json:"fecha_fin"`
	UnidadesInteres     string `json:"unidades_interes"`
	PlanesInteres       string `json:"planes_interes"`
	Activo              bool   `json:"activo"`
	PeriodoID           string `json:"periodo_id,omitempty"`
	NuevaEstructura     *bool  `json:"nueva_estructura,omitempty"`
	UsuarioModificacion string `json:"usuario_modificacion,omitempty"`
	FechaCreacion       string `json:"fecha_creacion,omitempty"`
	FechaModificacion   string `json:"fecha_modificacion,omitempty"`
}

// UnidadInteres es una unidad de unidades_interes: la dependencia de Oikos y su nombre.
type UnidadInteres struct {
	ID     IDUnidad `json:"Id"`
	Nombre string   `json:"Nombre"`
}

// IDUnidad es el Id de una unidad como texto. Se lee de un número o de un texto (14 y "14" son la
// misma unidad) y se escribe como número cuando lo es, como lo envía el cliente.
type IDUnidad string

// UnmarshalJSON lee el Id como número o como texto.
func (id *IDUnidad) UnmarshalJSON(contenido []byte) error {
	decodificador := json.NewDecoder(bytes.NewReader(contenido))
	decodificador.UseNumber()
	var valor interface{}
	if err := decodificador.Decode(&valor); err != nil {
		return err
	}
	switch v := valor.(type) {
	case json.Number:
		*id = IDUnidad(v.String())
	case string:
		*id = IDUnidad(strings.TrimSpace(v))
	case nil:
		*id = ""
	default:
		return fmt.Errorf("el Id de una unidad debe ser un número o un texto, no %s", contenido)
	}
	return nil
}

// MarshalJSON escribe el Id como número si lo es y, si no, como texto.
func (id IDUnidad) MarshalJSON() ([]byte, error) {
	if _, err := strconv.Atoi(string(id)); err == nil {
		return []byte(id), nil
	}
	return json.Marshal(string(id))
}

// unidades decodifica unidades_interes.
func (p PeriodoFormulacion) unidades() ([]UnidadInteres, error) {
	var unidades []UnidadInteres
	if err := json.Unmarshal([]byte(p.UnidadesInteres), &unidades); err != nil {
		return nil, fmt.Errorf("unidades_interes inválido en el periodo %s: %w", p.ID, err)
	}
	return unidades, nil
}

// incluye indica si la dependencia está en unidades_interes del periodo.
func (p PeriodoFormulacion) incluye(dependenciaID string) (bool, error) {
	unidades, err := p.unidades()
	if err != nil {
		return false, err
	}
	for _, unidad := range unidades {
		if string(unidad.ID) == dependenciaID {
			return true, nil
		}
	}
	return false, nil
}

// periodoQueRige devuelve el periodo que rige a la dependencia: el primero que la incluye, porque
// los periodos llegan del más reciente (fecha_modificacion) al más antiguo. Si una unidad quedó en
// dos periodos, por dos guardados al mismo tiempo, vale lo último que se guardó. Devuelve nil si
// ninguno la incluye, y error si un periodo tiene unidades_interes inválido.
func periodoQueRige(periodos []PeriodoFormulacion, dependenciaID string) (*PeriodoFormulacion, error) {
	dependenciaID = strings.TrimSpace(dependenciaID)
	for i := range periodos {
		incluye, err := periodos[i].incluye(dependenciaID)
		if err != nil {
			return nil, err
		}
		if incluye {
			return &periodos[i], nil
		}
	}
	return nil, nil
}

// unidadHabilitada indica si el periodo que rige a la dependencia cubre el día de hoy en Bogotá,
// inclusivo en los dos extremos. Responde error si un periodo tiene unidades_interes o fechas
// inválidas.
func unidadHabilitada(periodos []PeriodoFormulacion, dependenciaID string, hoy time.Time) (bool, error) {
	periodo, err := periodoQueRige(periodos, dependenciaID)
	if err != nil || periodo == nil {
		return false, err
	}
	ahora := hoy.In(zonaBogota)
	dia := time.Date(ahora.Year(), ahora.Month(), ahora.Day(), 0, 0, 0, 0, zonaBogota)
	inicio, err := diaGuardado(periodo.FechaInicio, zonaBogota)
	if err != nil {
		return false, fmt.Errorf("fecha_inicio inválida en el periodo %s: %w", periodo.ID, err)
	}
	fin, err := diaGuardado(periodo.FechaFin, zonaBogota)
	if err != nil {
		return false, fmt.Errorf("fecha_fin inválida en el periodo %s: %w", periodo.ID, err)
	}
	return !dia.Before(inicio) && !dia.After(fin), nil
}

// diaGuardado lee el día (AAAA-MM-DD) de una fecha guardada en el crud, en la zona indicada. Solo
// toma el día para que la hora y la zona con que se guardó no corran la fecha.
func diaGuardado(valor string, zona *time.Location) (time.Time, error) {
	if len(valor) < 10 {
		return time.Time{}, fmt.Errorf("fecha inválida: %q", valor)
	}
	return time.ParseInLocation("2006-01-02", valor[:10], zona)
}

// periodosFormulacion trae los registros activos de fechas de formulación de iniciativas.
func (s *Servicio) periodosFormulacion() ([]PeriodoFormulacion, error) {
	tipo, err := s.sistema.TipoSeguimientoFormulacion()
	if err != nil {
		return nil, err
	}
	return s.repo.PeriodosActivos(tipo.ID)
}

// habilitadaHoy indica si el periodo que rige a la dependencia la cubre hoy.
func habilitadaHoy(periodos []PeriodoFormulacion, dependenciaID string) (bool, error) {
	habilitada, err := unidadHabilitada(periodos, dependenciaID, time.Now())
	if err != nil {
		return false, registroDeFechasMalFormado(err)
	}
	return habilitada, nil
}

func registroDeFechasMalFormado(err error) *ErrorNegocio {
	return errorConfiguracion("un registro de fechas de formulación de iniciativas (%s) está mal formado: %v", CodigoTipoSeguimientoFormulacion, err)
}

// exigirFechasHabilitadas responde 409 si hoy la dependencia no tiene fechas, como cuando el
// estado de la iniciativa no permite la operación: el cliente recarga y la muestra en solo lectura.
func (s *Servicio) exigirFechasHabilitadas(dependenciaID string) error {
	periodos, err := s.periodosFormulacion()
	if err != nil {
		return err
	}
	habilitada, err := habilitadaHoy(periodos, dependenciaID)
	if err != nil {
		return err
	}
	if !habilitada {
		return errorConflicto("%s", mensajeFueraDeFechas)
	}
	return nil
}

// fechasDeConsulta indica, en la vista general y en el listado, qué iniciativas están fuera de las
// fechas de su unidad. Lee los registros la primera vez que los necesita y una sola vez por
// consulta. Si no se pueden revisar, la iniciativa se da por fuera de fechas (así queda cerrada,
// igual que al guardar) y el motivo va al log: la consulta sale igual.
type fechasDeConsulta struct {
	servicio *Servicio
	leidas   bool
	periodos []PeriodoFormulacion
	err      error
}

// fueraDeFechas indica si hoy no hay fechas habilitadas para la unidad de la iniciativa.
func (f *fechasDeConsulta) fueraDeFechas(plan *Plan) bool {
	if !f.leidas {
		f.leidas = true
		if f.periodos, f.err = f.servicio.periodosFormulacion(); f.err != nil {
			logs.Warn("iniciativaProyectoInversion: no se pudieron leer las fechas de formulación; las iniciativas se muestran fuera de fechas: %v", f.err)
		}
	}
	if f.err != nil {
		return true
	}
	habilitada, err := habilitadaHoy(f.periodos, plan.DependenciaID)
	if err != nil {
		logs.Warn("iniciativaProyectoInversion: la iniciativa %s se muestra fuera de fechas porque no se pudieron revisar: %v", plan.ID, err)
		return true
	}
	return !habilitada
}
