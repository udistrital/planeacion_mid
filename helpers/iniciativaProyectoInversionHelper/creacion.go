package iniciativaProyectoInversionHelper

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/astaxie/beego/logs"
)

// Plantillas lista las plantillas activas con las que se pueden crear
// iniciativas, de la más reciente a la más antigua.
func (s *Servicio) Plantillas() ([]PlantillaResumen, error) {
	tipo, err := s.sistema.TipoPlanIniciativa()
	if err != nil {
		return nil, err
	}
	planes, err := s.repo.BuscarPlanes(map[string]string{"tipo_plan_id": tipo.ID, "formato": "true", "activo": "true"})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(planes, func(i, j int) bool { return planes[i].FechaCreacion > planes[j].FechaCreacion })
	plantillas := make([]PlantillaResumen, 0, len(planes))
	for _, plan := range planes {
		if motivo := s.motivoPlantillaNoUsable(plan.ID); motivo != "" {
			logs.Info("iniciativaProyectoInversion: la plantilla %s (%s) no se ofrece para crear iniciativas: %s", plan.ID, plan.Nombre, motivo)
			continue
		}
		plantillas = append(plantillas, PlantillaResumen{ID: plan.ID, Nombre: plan.Nombre, Descripcion: plan.Descripcion})
	}
	return plantillas, nil
}

// plantillaVigente es la plantilla usable más reciente: con ella se crean las
// iniciativas cuando no se indica otra.
func (s *Servicio) plantillaVigente() (string, error) {
	plantillas, err := s.Plantillas()
	if err != nil {
		return "", err
	}
	if len(plantillas) == 0 {
		return "", errorConflicto("No hay una plantilla de iniciativas para proyectos de inversión disponible para crear la iniciativa. Comuníquese con el administrador del sistema.").
			conDetalle("no hay plantillas %s activas con submódulos. Se carga con database local/construccion-proyecto-inversion/cargar-construccion.js.", CodigoTipoPlanIniciativa)
	}
	return plantillas[0].ID, nil
}

// motivoPlantillaNoUsable devuelve por qué una plantilla no sirve para crear
// iniciativas (p. ej. una en construcción sin módulos ni submódulos), o "".
func (s *Servicio) motivoPlantillaNoUsable(plantillaID string) string {
	definicion, err := s.definiciones.Definicion(plantillaID)
	if err != nil {
		return err.Error()
	}
	if len(definicion.Submodulos()) == 0 {
		return "no tiene submódulos"
	}
	return ""
}

// CrearIniciativa crea el plan de la iniciativa y un submódulo vacío por cada
// submódulo de la plantilla (la indicada o, si no se indica, la más reciente). Si
// falla la creación de los submódulos, desactiva el plan. La crea el carril del
// formulador, para una de sus unidades (403 si no) y dentro de las fechas de
// formulación de esa unidad (409 si no).
//
// El plan guarda el documento del responsable (quien la crea, el único que la formula) y
// su nombre en Terceros, que el listado muestra sin volver a consultarlo. Si no se obtiene
// el nombre, la iniciativa se crea igual, sin él, y el motivo va al log.
func (s *Servicio) CrearIniciativa(solicitud SolicitudCrearIniciativa) (*ResumenIniciativa, error) {
	dependenciaID := strings.TrimSpace(solicitud.DependenciaID)
	if dependenciaID == "" {
		return nil, errorSolicitud("Seleccione la unidad para la que se crea la iniciativa.")
	}
	q, err := s.solicitante(solicitud.Actor)
	if err != nil {
		return nil, err
	}
	vigencias, err := textoVigencias(solicitud.Vigencias)
	if err != nil {
		return nil, err
	}
	rol, err := q.rolEnUnidad(&CarrilFormulador, dependenciaID)
	if err != nil {
		return nil, err
	}
	if rol == "" {
		return nil, errorProhibido("Solo puede crear iniciativas para sus unidades y con un rol de formulador.").
			conDetalle("el usuario %s con roles %v no formula en la dependencia %s", q.Usuario, q.Roles, dependenciaID)
	}
	if err := s.exigirFechasHabilitadas(dependenciaID); err != nil {
		return nil, err
	}
	responsable := q.Usuario
	tipo, err := s.sistema.TipoPlanIniciativa()
	if err != nil {
		return nil, err
	}
	plantillaID := strings.TrimSpace(solicitud.PlantillaID)
	if plantillaID == "" {
		if plantillaID, err = s.plantillaVigente(); err != nil {
			return nil, err
		}
	}
	definicion, err := s.definiciones.Definicion(plantillaID)
	if err != nil {
		return nil, err
	}
	if definicion.TipoPlanID != tipo.ID {
		return nil, errorSolicitud("La plantilla indicada no es de iniciativas para proyectos de inversión.").
			conDetalle("la plantilla %s tiene tipo_plan_id %s y se esperaba %s", plantillaID, definicion.TipoPlanID, tipo.ID)
	}
	submodulos := definicion.Submodulos()
	if len(submodulos) == 0 {
		return nil, errorSolicitud("La plantilla indicada no tiene submódulos.").conDetalle("la plantilla %s no tiene submódulos", plantillaID)
	}
	iniciativaSinFormular, err := s.sistema.EstadoIniciativa(EstadoIniciativaSinFormular)
	if err != nil {
		return nil, err
	}
	sinFormular, err := s.sistema.EstadoSubmodulo(EstadoSubmoduloSinFormular)
	if err != nil {
		return nil, err
	}

	nombre := strings.TrimSpace(solicitud.Nombre)
	if nombre == "" {
		nombre = nombreIniciativaInicial
	}
	responsableNombre, err := s.nombreTercero(responsable)
	if err != nil {
		logs.Warn("iniciativaProyectoInversion: la iniciativa de la dependencia %s se crea sin el nombre de su responsable: %v", dependenciaID, err)
	}
	creado, err := s.repo.CrearPlan(Plan{
		Nombre:            nombre,
		Descripcion:       "Iniciativa formulada con la plantilla «" + definicion.Nombre + "»",
		TipoPlanID:        tipo.ID,
		AplicativoID:      aplicativoPlaneacion,
		Responsable:       responsable,
		ResponsableNombre: responsableNombre,
		Activo:            true,
		Formato:           false,
		FormatoID:         definicion.PlantillaID,
		DependenciaID:     dependenciaID,
		EstadoPlanID:      iniciativaSinFormular.ID,
		VigenciaAplica:    vigencias,
	})
	if err != nil {
		return nil, err
	}

	nuevos := make([]NuevoSubmodulo, 0, len(submodulos))
	for _, submodulo := range submodulos {
		nuevos = append(nuevos, NuevoSubmodulo{PlanID: creado.ID, Submodulo: submodulo.Clave(), EstadoSubmoduloID: sinFormular.ID, Datos: Datos{}})
	}
	if _, err := s.repo.CrearSubmodulos(nuevos); err != nil {
		if errDesactivar := s.repo.DesactivarPlan(creado.ID); errDesactivar != nil {
			logs.Error("iniciativaProyectoInversion: no se pudo desactivar el plan %s tras fallar sus submódulos: %v", creado.ID, errDesactivar)
		}
		return nil, err
	}
	return s.Resumen(creado.ID, q.Actor)
}

// textoVigencias valida que las vigencias sean una lista JSON y la devuelve como
// texto, igual que vigencia_aplica de PED y PI.
func textoVigencias(vigencias json.RawMessage) (string, error) {
	if len(vigencias) == 0 || string(vigencias) == "null" {
		return "", nil
	}
	var lista []interface{}
	if err := json.Unmarshal(vigencias, &lista); err != nil {
		return "", errorFormatoSolicitud("vigencias debe ser una lista JSON: %v", err)
	}
	return string(vigencias), nil
}
