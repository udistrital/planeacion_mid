package iniciativaInversionHelper

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/astaxie/beego/logs"
)

// El reporte de una iniciativa aprobada es un PDF con todo lo diligenciado. Cuando queda aprobada, el
// mid arma sus datos (armado_reporte.go), plantillas_mid llena con ellos la plantilla registrada en
// plantillas_crud (docs/Plantilla PDF - Iniciativas de inversión.html) y la convierte en PDF, y el PDF
// se sube al gestor documental; su enlace queda en el documento_id del plan. Se genera una sola vez,
// porque después de aprobada nadie edita la iniciativa.

// nombreArchivoReporte es el nombre del PDF en el gestor documental y en el visor.
const nombreArchivoReporte = "Iniciativa de inversión aprobada.pdf"

// mensajeReporte es lo que ve el usuario cuando el reporte no se pudo generar.
const mensajeReporte = "No se pudo generar el reporte de la iniciativa. Intente de nuevo más tarde."

// ReporteIniciativa es el PDF de una iniciativa aprobada en el gestor documental: Enlace es el
// identificador con el que el cliente lo pide al gestor y Nombre, el del archivo.
type ReporteIniciativa struct {
	Enlace string `json:"enlace"`
	Nombre string `json:"nombre"`
}

// RenderizadorPlantillas llena una plantilla de plantillas_crud con datos y la convierte en PDF.
type RenderizadorPlantillas interface {
	// Renderizar devuelve el PDF en base64.
	Renderizar(plantillaID string, datos interface{}) (string, error)
}

// ConReporte conecta el servicio con plantillas_mid y la plantilla del PDF registrada en plantillas_crud.
// Sin ellos (sin host o sin plantilla), las iniciativas se aprueban igual y el reporte responde que el
// módulo no está configurado.
func (s *Servicio) ConReporte(plantillas RenderizadorPlantillas, plantillaID string) *Servicio {
	s.plantillas = plantillas
	s.plantillaReporte = strings.TrimSpace(plantillaID)
	return s
}

// Reporte devuelve el reporte de la iniciativa aprobada. Si al aprobarla no se generó (falló
// plantillas_mid o el gestor documental), lo genera ahora. Lo pide quien consulta la iniciativa (403 si
// no); antes de Aprobado responde 409.
func (s *Servicio) Reporte(iniciativaID string, actor Actor) (*ReporteIniciativa, error) {
	q, err := s.solicitante(actor)
	if err != nil {
		return nil, err
	}
	ctx, err := s.cargarIniciativa(iniciativaID)
	if err != nil {
		return nil, err
	}
	if err := exigirConsulta(q, ctx.plan); err != nil {
		return nil, err
	}
	if ctx.estado.Codigo != EstadoIniciativaAprobada {
		return nil, errorConflicto("El reporte está disponible cuando la iniciativa queda aprobada; esta está «%s».", ctx.estado.Nombre)
	}
	if ctx.plan.DocumentoID != "" {
		return reporteDe(ctx.plan), nil
	}
	if err := s.reporteConfigurado(); err != nil {
		return nil, err
	}
	candado := s.candadoReporte(iniciativaID)
	candado.Lock()
	defer candado.Unlock()
	// Mientras esperaba el candado, la aprobación u otra solicitud pudo generarlo.
	if ctx, err = s.cargarIniciativa(iniciativaID); err != nil {
		return nil, err
	}
	if ctx.plan.DocumentoID != "" {
		return reporteDe(ctx.plan), nil
	}
	return s.generarReporte(ctx)
}

func reporteDe(plan *Plan) *ReporteIniciativa {
	return &ReporteIniciativa{Enlace: plan.DocumentoID, Nombre: nombreArchivoReporte}
}

// generarReporteAlAprobar genera el reporte de la iniciativa que acaba de quedar aprobada, en segundo
// plano para no demorar el veredicto. Toma el candado antes de soltar la solicitud: quien pida el
// reporte mientras se genera espera y recibe este. Si falla, el motivo queda en el log y el reporte se
// genera la primera vez que alguien lo pida.
func (s *Servicio) generarReporteAlAprobar(ctx *contextoIniciativa) {
	if err := s.reporteConfigurado(); err != nil {
		logs.Warn("iniciativaInversion: la iniciativa %s quedó aprobada sin reporte: %v", ctx.plan.ID, err)
		return
	}
	candado := s.candadoReporte(ctx.plan.ID)
	candado.Lock()
	s.segundoPlano(func() {
		defer candado.Unlock()
		defer func() {
			if causa := recover(); causa != nil {
				logs.Error("iniciativaInversion: falló la generación del reporte de la iniciativa %s: %v", ctx.plan.ID, causa)
			}
		}()
		if _, err := s.generarReporte(ctx); err != nil {
			logs.Warn("iniciativaInversion: no se generó el reporte de la iniciativa aprobada %s; se generará cuando se pida: %v", ctx.plan.ID, err)
		}
	})
}

// generarReporte arma los datos, los escapa para HTML, los convierte en PDF con plantillas_mid, sube
// el PDF al gestor documental y deja su enlace en el plan. Si falla al guardar el enlace, el PDF queda
// en el gestor sin usarse y la siguiente vez se genera otro.
func (s *Servicio) generarReporte(ctx *contextoIniciativa) (*ReporteIniciativa, error) {
	datos, err := armarReporte(ctx, s.catalogos)
	if err != nil {
		return nil, errorGeneracion("armar los datos", err)
	}
	escaparReporte(datos)
	pdf, err := s.plantillas.Renderizar(s.plantillaReporte, datos)
	if err != nil {
		return nil, errorGeneracion("convertir la plantilla en PDF", err)
	}
	archivo, err := s.gestor.Subir(DocumentoGestor{
		Nombre:      nombreArchivoReporte,
		Descripcion: "Reporte de la iniciativa de inversión aprobada " + ctx.plan.ID,
		Contenido:   pdf,
	})
	if err != nil {
		return nil, errorGeneracion("subir el PDF al gestor documental", err)
	}
	plan := *ctx.plan
	plan.DocumentoID = archivo.Enlace
	if err := s.repo.ActualizarPlan(plan); err != nil {
		return nil, errorGeneracion(fmt.Sprintf("guardar el enlace %s en el plan", archivo.Enlace), err)
	}
	ctx.plan.DocumentoID = archivo.Enlace
	return reporteDe(ctx.plan), nil
}

func errorGeneracion(paso string, err error) *ErrorNegocio {
	return nuevoError(http.StatusBadGateway, "%s", mensajeReporte).conDetalle("reporte: al %s: %v", paso, err)
}

// reporteConfigurado exige plantillas_mid, la plantilla del PDF y el gestor documental.
func (s *Servicio) reporteConfigurado() error {
	if s.plantillas == nil || s.plantillaReporte == "" || s.gestor == nil {
		return errorConfiguracion("el reporte de las iniciativas necesita PlantillasMidService (PLANTILLAS_MID_SERVICE) y PlantillaReporteIniciativa (PLANTILLA_REPORTE_INICIATIVA) en conf/app.conf")
	}
	return nil
}

// candadoReporte es el candado de la generación del reporte de una iniciativa, para no subirlo dos veces.
func (s *Servicio) candadoReporte(iniciativaID string) *sync.Mutex {
	candado, _ := s.candadosReporte.LoadOrStore(iniciativaID, &sync.Mutex{})
	return candado.(*sync.Mutex)
}

// ClientePlantillas implementa RenderizadorPlantillas con plantillas_mid: POST /plantilla/renderizar
// con { plantilla_id, data }. plantillas_mid lee la plantilla de plantillas_crud, la llena con data,
// la convierte en PDF y responde el PDF en base64 en el Data del sobre.
type ClientePlantillas struct {
	base string
	http *http.Client
}

// NuevoClientePlantillas crea el cliente. El host incluye el esquema y la versión, como los demás de
// conf/app.conf (PlantillasMidService).
func NuevoClientePlantillas(host string) *ClientePlantillas {
	return &ClientePlantillas{base: strings.TrimSuffix(strings.TrimSpace(host), "/"), http: &http.Client{Timeout: 2 * time.Minute}}
}

// Renderizar implementa RenderizadorPlantillas. Exige que lo que responde sea un PDF: si la
// plantilla falla al llenarse, plantillas_mid responde Success: true con Data vacío.
func (c *ClientePlantillas) Renderizar(plantillaID string, datos interface{}) (string, error) {
	if c.base == "" {
		return "", errorConfiguracion("falta PlantillasMidService (PLANTILLAS_MID_SERVICE) en conf/app.conf")
	}
	cuerpo, err := json.Marshal(map[string]interface{}{"plantilla_id": plantillaID, "data": datos})
	if err != nil {
		return "", fmt.Errorf("no se pudieron serializar los datos de la plantilla %s: %w", plantillaID, err)
	}
	ruta := c.base + "/plantilla/renderizar"
	respuesta, err := c.http.Post(ruta, "application/json", bytes.NewReader(cuerpo))
	if err != nil {
		return "", errorServicio("no se pudo conectar con plantillas_mid (%s): %v", ruta, err)
	}
	defer respuesta.Body.Close()
	contenido, err := io.ReadAll(io.LimitReader(respuesta.Body, 64<<20))
	if err != nil {
		return "", errorServicio("no se pudo leer la respuesta de plantillas_mid (%s): %v", ruta, err)
	}
	var sobre sobreCrud
	if err := json.Unmarshal(contenido, &sobre); err != nil {
		return "", errorServicio("plantillas_mid respondió HTTP %d sin JSON válido (%s): %s", respuesta.StatusCode, ruta, recortar(contenido))
	}
	status := codigoReal(respuesta.StatusCode, sobre.Status)
	var pdf string
	if status >= 400 || (sobre.Success != nil && !*sobre.Success) || json.Unmarshal(sobre.Data, &pdf) != nil {
		return "", errorServicio("plantillas_mid respondió %d al renderizar la plantilla %s (%s): %s", status, plantillaID, ruta, recortar(contenido))
	}
	if pdf == "" {
		return "", errorServicio("plantillas_mid respondió vacío al renderizar la plantilla %s (%s): la plantilla falló al llenarse con los datos", plantillaID, ruta)
	}
	if contenidoPDF, err := base64.StdEncoding.DecodeString(pdf); err != nil || !bytes.HasPrefix(contenidoPDF, []byte("%PDF")) {
		return "", errorServicio("plantillas_mid no respondió un PDF en base64 al renderizar la plantilla %s (%s): %s", plantillaID, ruta, recortar([]byte(pdf)))
	}
	return pdf, nil
}
