package iniciativaProyectoInversionHelper

import (
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	aplicativoPlaneacion    = "idPlaneacion"
	nombreIniciativaInicial = "Iniciativa sin nombre"
)

// Servicio reúne los casos de uso de las iniciativas para proyectos de inversión. Cada uno está en
// el archivo de su tema (ver «Organización del paquete» en documentacion/iniciativa-proyecto-inversion.md).
type Servicio struct {
	repo         Repositorio
	definiciones FuenteDefiniciones
	catalogos    ProveedorCatalogos
	gestor       GestorDocumental
	sistema      *catalogosSistema
	normalizador *Normalizador
	validador    *Validador

	// dependencias consulta el nombre de las dependencias (Oikos) para el listado.
	// Si es nil, el listado sale sin nombre de dependencia.
	dependencias FuenteNombreDependencia

	// terceros consulta en Terceros el nombre de quien crea la iniciativa, observa o sube
	// un anexo. Si es nil, se guardan sin nombre.
	terceros FuenteNombreTercero

	// unidades da los ids de las unidades de cada usuario, con los que se decide qué iniciativas
	// consulta y sobre cuáles actúa como formulador o Jefe (ver permisos.go); unidadesConNombre,
	// las unidades con su nombre, entre las que el usuario elige la de una iniciativa nueva.
	unidades          FuenteDependenciasUsuario
	unidadesConNombre FuenteUnidadesUsuario

	// personas (Terceros) y roles (autenticacion_mid) dan quiénes reciben las notificaciones (ver
	// destinatarios.go); roles también da el documento y los roles de quien hace cada solicitud (ver
	// identidad.go).
	personas FuentePersonas
	roles    FuenteRolesUsuario

	// plantillas (plantillas_mid) convierte en PDF la plantilla plantillaReporte con los datos de una
	// iniciativa aprobada (ver reporte.go). Sin ellas, las iniciativas se aprueban igual y el reporte
	// responde que el módulo no está configurado. candadosReporte evita generar dos veces el de una
	// iniciativa, y segundoPlano ejecuta la generación que sigue a la aprobación.
	plantillas       RenderizadorPlantillas
	plantillaReporte string
	candadosReporte  sync.Map
	segundoPlano     func(tarea func())
}

const (
	// duracionCacheUnidades es cuánto se guardan en memoria las unidades y los roles de un usuario,
	// y el actor de cada token.
	duracionCacheUnidades = 5 * time.Minute
	// duracionCacheDefiniciones es cuánto se guarda en memoria la definición de una plantilla: un
	// cambio en Construcción se ve a más tardar en ese tiempo, como el de un catálogo.
	duracionCacheDefiniciones = 10 * time.Minute
)

// Configuracion son las direcciones de los servicios que usa el módulo, con esquema, como en
// conf/app.conf, y la plantilla del reporte en PDF.
type Configuracion struct {
	PlanesCrud       string // PlanesService
	Terceros         string // TercerosService
	Oikos            string // OikosService
	Parametros       string // ParametrosService
	GestorDocumental string // GestorDocumental
	Documentos       string // DocumentosCrudService (documentos_crud, sin versión: la agrega el cliente)
	Autenticacion    string // AutenticacionMidService (autenticacion_mid, URL interna, sin versión: la agrega el cliente)
	PlantillasMid    string // PlantillasMidService (sin versión: la agrega el cliente)
	PlantillaReporte string // PlantillaReporteIniciativaId: id de la plantilla del PDF en plantillas_crud
}

// versionAPI es la versión de las rutas de documentos_crud, autenticacion_mid y plantillas_mid. Sus
// variables de entorno (DOCUMENTOS_CRUD_SERVICE, AUTENTICACION_MID_SERVICE y PLANTILLAS_MID_SERVICE)
// traen solo el host, y el cliente de cada uno le agrega la versión con conVersion.
const versionAPI = "/v1"

// conVersion devuelve el host sin espacios ni "/" al final y con versionAPI agregada. Si el host ya
// termina en versionAPI no la repite, y si está vacío lo deja vacío (falta configurarlo).
func conVersion(host string) string {
	host = strings.TrimSuffix(strings.TrimSpace(host), "/")
	if host == "" || strings.HasSuffix(host, versionAPI) {
		return host
	}
	return host + versionAPI
}

// NuevoServicio arma el servicio con lo que necesita siempre: planes_crud, las definiciones de
// las plantillas, los catálogos y el gestor documental. Lo demás lo conecta NuevoServicioPorDefecto.
func NuevoServicio(repo Repositorio, definiciones FuenteDefiniciones, catalogos ProveedorCatalogos, gestor GestorDocumental) *Servicio {
	return &Servicio{
		repo:         repo,
		definiciones: definiciones,
		catalogos:    catalogos,
		gestor:       gestor,
		sistema:      nuevosCatalogosSistema(repo),
		normalizador: NuevoNormalizador(catalogos),
		validador:    NuevoValidador(catalogos),
		segundoPlano: func(tarea func()) { go tarea() },
	}
}

// NuevoServicioPorDefecto conecta el servicio con los servicios de la configuración, con caché de
// definiciones y de catálogos: los de la colección elemento_catalogo; para el catálogo sedes, los
// espacios físicos de tipo SEDE de Oikos, y para los del Plan Distrital de Desarrollo, el Plan
// Estratégico de Desarrollo y el Plan Indicativo, el árbol de esos planes. Oikos también da el
// nombre de la dependencia en el listado de iniciativas; Terceros, el de quien crea la iniciativa,
// observa o sube un anexo, las unidades de cada usuario y los correos de las notificaciones;
// Parametros, los cargos con los que una vinculación da unidad; documentos_crud, el tipo de
// documento de los anexos; autenticacion_mid, el documento y los roles de quien hace cada solicitud
// (el middleware de auditoría ya validó su token) y de quienes pueden recibir las notificaciones, y plantillas_mid, el
// reporte en PDF.
func NuevoServicioPorDefecto(configuracion Configuracion) *Servicio {
	crud := NuevoClienteCrud(configuracion.PlanesCrud)
	definiciones := NuevaCacheDefiniciones(NuevoCargadorDefiniciones(crud, crud, 8), duracionCacheDefiniciones)
	catalogos := NuevoRepositorioConInstrumentos(NuevoRepositorioConSedes(crud, NuevoClienteSedesOikos(configuracion.Oikos)), crud, time.Minute, 8)
	gestor := NuevoClienteGestorDocumental(configuracion.GestorDocumental, configuracion.Documentos)
	servicio := NuevoServicio(crud, definiciones, NuevosCatalogosConCache(catalogos, 10*time.Minute), gestor)

	personas := NuevoClienteUnidades(configuracion.Terceros, configuracion.Oikos, configuracion.Parametros)
	unidades := NuevasUnidades(personas)
	servicio.dependencias = personas
	servicio.terceros = personas
	servicio.unidades = NuevaCacheDependencias(unidades, duracionCacheUnidades)
	servicio.unidadesConNombre = unidades
	servicio.personas = personas
	servicio.roles = NuevaCacheRoles(NuevoClienteAutenticacion(configuracion.Autenticacion), duracionCacheUnidades)
	servicio.plantillas = NuevoClientePlantillas(configuracion.PlantillasMid)
	servicio.plantillaReporte = strings.TrimSpace(configuracion.PlantillaReporte)
	return servicio
}

// FuenteNombreTercero devuelve el nombre completo de quien tiene un documento en Terceros (la
// implementa ClienteUnidades).
type FuenteNombreTercero interface {
	NombreTercero(documento string) (string, error)
}

// nombreTercero devuelve el nombre en Terceros de quien tiene el documento. Si falla, quien
// llama guarda sin nombre y deja el motivo en el log.
func (s *Servicio) nombreTercero(documento string) (string, error) {
	if s.terceros == nil {
		return "", errors.New("el servicio no tiene cliente de Terceros")
	}
	return s.terceros.NombreTercero(documento)
}
