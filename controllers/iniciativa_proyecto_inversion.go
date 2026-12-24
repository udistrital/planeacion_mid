package controllers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"sync"

	"github.com/astaxie/beego"
	"github.com/astaxie/beego/logs"
	"github.com/udistrital/planeacion_mid/helpers"
	"github.com/udistrital/planeacion_mid/helpers/iniciativaProyectoInversionHelper"
	"github.com/udistrital/utils_oas/auditoria"
)

// IniciativaProyectoInversionController expone la formulación de las iniciativas para proyectos de
// inversión con plantillas de Construcción, y sus fechas de formulación. Solo traduce HTTP; la
// lógica está en helpers/iniciativaProyectoInversionHelper. Toda solicitud trae el token de la
// sesión en el encabezado Authorization: de él sale quién la hace (sin token válido, 401).
type IniciativaProyectoInversionController struct {
	beego.Controller
}

var (
	servicioIniciativa       *iniciativaProyectoInversionHelper.Servicio
	servicioIniciativaUnaVez sync.Once
)

func servicioIniciativas() *iniciativaProyectoInversionHelper.Servicio {
	servicioIniciativaUnaVez.Do(func() {
		servicioIniciativa = iniciativaProyectoInversionHelper.NuevoServicioPorDefecto(iniciativaProyectoInversionHelper.Configuracion{
			PlanesCrud:       beego.AppConfig.String("PlanesService"),
			Terceros:         beego.AppConfig.String("TercerosService"),
			Oikos:            beego.AppConfig.String("OikosService"),
			Parametros:       beego.AppConfig.String("ParametrosService"),
			GestorDocumental: beego.AppConfig.String("GestorDocumental"),
			Documentos:       beego.AppConfig.String("DocumentosCrudService"),
			Autenticacion:    beego.AppConfig.String("AutenticacionMidService"),
			PlantillasMid:    beego.AppConfig.String("PlantillasMidService"),
			PlantillaReporte: beego.AppConfig.String("PlantillaReporteIniciativaId"),
		})
	})
	return servicioIniciativa
}

// URLMapping ...
func (c *IniciativaProyectoInversionController) URLMapping() {
	c.Mapping("ListarPlantillas", c.ListarPlantillas)
	c.Mapping("ListarIniciativas", c.ListarIniciativas)
	c.Mapping("CrearIniciativa", c.CrearIniciativa)
	c.Mapping("ObtenerIniciativa", c.ObtenerIniciativa)
	c.Mapping("ObtenerDestinatarios", c.ObtenerDestinatarios)
	c.Mapping("ObtenerReporte", c.ObtenerReporte)
	c.Mapping("ObtenerDefinicion", c.ObtenerDefinicion)
	c.Mapping("ObtenerSubmodulo", c.ObtenerSubmodulo)
	c.Mapping("GuardarSubmodulo", c.GuardarSubmodulo)
	c.Mapping("SubirDocumento", c.SubirDocumento)
	c.Mapping("AgregarObservacion", c.AgregarObservacion)
	c.Mapping("RevisarSubmodulo", c.RevisarSubmodulo)
	c.Mapping("EjecutarAccion", c.EjecutarAccion)
	c.Mapping("ObtenerCatalogo", c.ObtenerCatalogo)
	c.Mapping("ObtenerUnidades", c.ObtenerUnidades)
	c.Mapping("ConsultarFechasFormulacion", c.ConsultarFechasFormulacion)
	c.Mapping("HabilitarFechasFormulacion", c.HabilitarFechasFormulacion)
}

// ObtenerUnidades ...
// @Title ObtenerUnidades
// @Description Unidades (dependencias de Oikos) del usuario según sus vinculaciones activas en Terceros, con los mismos cargos que Formulación. Lista vacía si no tiene ninguna. Cada usuario consulta solo las suyas
// @Param	documento	path	string	true	"Documento del usuario de la sesión"
// @Success 200 {object} []iniciativaProyectoInversionHelper.Unidad
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 El documento no es el del usuario de la sesión
// @Failure 502 Error consultando Terceros u Oikos
// @router /unidades/:documento [get]
func (c *IniciativaProyectoInversionController) ObtenerUnidades() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	unidades, err := servicioIniciativas().UnidadesDe(c.Ctx.Input.Param(":documento"), actor)
	c.responder(http.StatusOK, unidades, err)
}

// ConsultarFechasFormulacion ...
// @Title ConsultarFechasFormulacion
// @Description Fechas de formulación de iniciativas de una unidad: las del registro más reciente que la tiene, el mismo con el que se habilita o se cierra la formulación. encontrado es false si la unidad no tiene fechas
// @Param	dependencia_id	query	string	true	"Id de la dependencia (Oikos)"
// @Success 200 {object} iniciativaProyectoInversionHelper.FechasFormulacion
// @Failure 400 Falta la unidad
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 502 Error consultando planes_crud
// @router /fechas-formulacion [get]
func (c *IniciativaProyectoInversionController) ConsultarFechasFormulacion() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	if _, ok := c.actor(); !ok {
		return
	}
	fechas, err := servicioIniciativas().FechasDeUnidad(c.GetString("dependencia_id"))
	c.responder(http.StatusOK, fechas, err)
}

// HabilitarFechasFormulacion ...
// @Title HabilitarFechasFormulacion
// @Description La OAP habilita un rango de fechas de formulación de iniciativas a unas unidades. Cada unidad queda en un solo registro activo, el de ese rango: lo último que se guarda es lo que vale. Quien las habilita es el usuario de la sesión. Responde los registros escritos
// @Param	body	body	iniciativaProyectoInversionHelper.SolicitudFechasFormulacion	true	"fecha_inicio, fecha_fin (RFC 3339 o AAAA-MM-DD) y unidades ([{ Id, Nombre }])"
// @Success 200 {object} []iniciativaProyectoInversionHelper.PeriodoFormulacion
// @Failure 400 Fechas inválidas, el inicio es posterior al fin o no hay unidades
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 El usuario no es de la OAP
// @Failure 502 Error en planes_crud
// @router /fechas-formulacion [put]
func (c *IniciativaProyectoInversionController) HabilitarFechasFormulacion() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	var solicitud iniciativaProyectoInversionHelper.SolicitudFechasFormulacion
	if !c.leerCuerpo(&solicitud) {
		return
	}
	solicitud.Actor = actor
	periodos, err := servicioIniciativas().HabilitarFechas(solicitud)
	c.responder(http.StatusOK, periodos, err)
}

// ListarPlantillas ...
// @Title ListarPlantillas
// @Description Plantillas (construcciones) activas de iniciativas para proyectos de inversión
// @Success 200 {object} []iniciativaProyectoInversionHelper.PlantillaResumen
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 502 Error consultando planes_crud
// @router /plantillas [get]
func (c *IniciativaProyectoInversionController) ListarPlantillas() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	if _, ok := c.actor(); !ok {
		return
	}
	plantillas, err := servicioIniciativas().Plantillas()
	c.responder(http.StatusOK, plantillas, err)
}

// ListarIniciativas ...
// @Title ListarIniciativas
// @Description Iniciativas activas que consulta el usuario de la sesión (la OAP, todas; los demás, las de sus unidades), con su número, su estado general y lo que el usuario hace con cada una, de la más reciente a la más antigua
// @Success 200 {object} []iniciativaProyectoInversionHelper.IniciativaListado
// @Failure 401 Falta el token de la sesión o no es válido
// @router /iniciativas [get]
func (c *IniciativaProyectoInversionController) ListarIniciativas() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	iniciativas, err := servicioIniciativas().ListarIniciativas(actor)
	c.responder(http.StatusOK, iniciativas, err)
}

// CrearIniciativa ...
// @Title CrearIniciativa
// @Description Crea una iniciativa con todos sus submódulos sin formular, a nombre del usuario de la sesión. Si no se indica la plantilla, usa la más reciente
// @Param	body	body	iniciativaProyectoInversionHelper.SolicitudCrearIniciativa	true	"dependencia_id, plantilla_id (opcional), nombre (opcional), vigencias (opcional, lista JSON)"
// @Success 201 {object} iniciativaProyectoInversionHelper.ResumenIniciativa
// @Failure 400 Solicitud inválida
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 El usuario no formula en esa unidad
// @Failure 409 Fuera de las fechas de formulación de la unidad
// @router /iniciativas [post]
func (c *IniciativaProyectoInversionController) CrearIniciativa() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	var solicitud iniciativaProyectoInversionHelper.SolicitudCrearIniciativa
	if !c.leerCuerpo(&solicitud) {
		return
	}
	solicitud.Actor = actor
	resumen, err := servicioIniciativas().CrearIniciativa(solicitud)
	c.responder(http.StatusCreated, resumen, err)
}

// ObtenerIniciativa ...
// @Title ObtenerIniciativa
// @Description Vista general: estado de la iniciativa y de cada submódulo, y lo que el usuario de la sesión puede hacer con ella (permisos y acciones)
// @Param	id	path	string	true	"Id de la iniciativa"
// @Success 200 {object} iniciativaProyectoInversionHelper.ResumenIniciativa
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 La iniciativa es de una unidad que el usuario no consulta
// @Failure 404 No existe
// @router /iniciativas/:id [get]
func (c *IniciativaProyectoInversionController) ObtenerIniciativa() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	resumen, err := servicioIniciativas().Resumen(c.Ctx.Input.Param(":id"), actor)
	c.responder(http.StatusOK, resumen, err)
}

// ObtenerDestinatarios ...
// @Title ObtenerDestinatarios
// @Description Quiénes reciben la notificación de que la iniciativa llegó a su estado actual (documento y correo institucional): Por aprobar, quienes tienen JEFE_DEPENDENCIA en su unidad; Por revisar OAP, quienes tienen PLANEACION o ASISTENTE_PLANEACION en Planeación; En revisión OAP, Por corregir, Aprobado y Rechazada, el responsable. En los demás estados, listas vacías
// @Param	id	path	string	true	"Id de la iniciativa"
// @Success 200 {object} iniciativaProyectoInversionHelper.Destinatarios
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 La iniciativa es de una unidad que el usuario no consulta
// @Failure 404 No existe
// @Failure 502 Error consultando Terceros
// @router /iniciativas/:id/destinatarios [get]
func (c *IniciativaProyectoInversionController) ObtenerDestinatarios() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	destinatarios, err := servicioIniciativas().Destinatarios(c.Ctx.Input.Param(":id"), actor)
	c.responder(http.StatusOK, destinatarios, err)
}

// ObtenerReporte ...
// @Title ObtenerReporte
// @Description Reporte en PDF de la iniciativa aprobada: el enlace del archivo en el gestor documental y su nombre. Se genera al aprobarla; si entonces falló, se genera ahora
// @Param	id	path	string	true	"Id de la iniciativa"
// @Success 200 {object} iniciativaProyectoInversionHelper.ReporteIniciativa
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 La iniciativa es de una unidad que el usuario no consulta
// @Failure 404 No existe
// @Failure 409 La iniciativa no está aprobada
// @Failure 502 Error en plantillas_mid o en el gestor documental
// @router /iniciativas/:id/reporte [get]
func (c *IniciativaProyectoInversionController) ObtenerReporte() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	reporte, err := servicioIniciativas().Reporte(c.Ctx.Input.Param(":id"), actor)
	c.responder(http.StatusOK, reporte, err)
}

// ObtenerDefinicion ...
// @Title ObtenerDefinicion
// @Description Construcción (submódulos y campos) de la plantilla de la iniciativa
// @Param	id	path	string	true	"Id de la iniciativa"
// @Success 200 {object} iniciativaProyectoInversionHelper.Definicion
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 La iniciativa es de una unidad que el usuario no consulta
// @Failure 404 No existe
// @router /iniciativas/:id/definicion [get]
func (c *IniciativaProyectoInversionController) ObtenerDefinicion() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	definicion, err := servicioIniciativas().Definicion(c.Ctx.Input.Param(":id"), actor)
	c.responder(http.StatusOK, definicion, err)
}

// ObtenerSubmodulo ...
// @Title ObtenerSubmodulo
// @Description Datos de un submódulo, sus errores vigentes y los datos de los submódulos de los que depende
// @Param	id	path	string	true	"Id de la iniciativa"
// @Param	clave	path	string	true	"Clave del submódulo (p. ej. problematica)"
// @Success 200 {object} iniciativaProyectoInversionHelper.SubmoduloConRelacionadas
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 La iniciativa es de una unidad que el usuario no consulta
// @Failure 404 No existe la iniciativa o el submódulo
// @router /iniciativas/:id/submodulos/:clave [get]
func (c *IniciativaProyectoInversionController) ObtenerSubmodulo() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	submodulo, err := servicioIniciativas().ObtenerSubmodulo(c.Ctx.Input.Param(":id"), c.Ctx.Input.Param(":clave"), actor)
	c.responder(http.StatusOK, submodulo, err)
}

// GuardarSubmodulo ...
// @Title GuardarSubmodulo
// @Description Guarda los datos de un submódulo. Responde los errores de validación; el submódulo queda Formulado solo si no hay errores
// @Param	id	path	string	true	"Id de la iniciativa"
// @Param	clave	path	string	true	"Clave del submódulo"
// @Param	body	body	iniciativaProyectoInversionHelper.SolicitudGuardarSubmodulo	true	"version (la consultada) y datos"
// @Success 200 {object} iniciativaProyectoInversionHelper.SubmoduloVista
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 El usuario no formula la iniciativa
// @Failure 409 La iniciativa no se puede editar, el submódulo está aprobado o cambió desde que se consultó, o está fuera de fechas
// @router /iniciativas/:id/submodulos/:clave [put]
func (c *IniciativaProyectoInversionController) GuardarSubmodulo() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	var solicitud iniciativaProyectoInversionHelper.SolicitudGuardarSubmodulo
	if !c.leerCuerpo(&solicitud) {
		return
	}
	solicitud.Actor = actor
	submodulo, err := servicioIniciativas().GuardarSubmodulo(c.Ctx.Input.Param(":id"), c.Ctx.Input.Param(":clave"), solicitud)
	c.responder(http.StatusOK, submodulo, err)
}

// SubirDocumento ...
// @Title SubirDocumento
// @Description Sube el archivo de un campo documento (Anexos) al gestor documental y responde su referencia. No cambia el submódulo: la referencia queda en la iniciativa al guardarlo (PUT .../submodulos/:clave)
// @Param	id	path	string	true	"Id de la iniciativa"
// @Param	clave	path	string	true	"Clave del submódulo (p. ej. anexos)"
// @Param	body	body	iniciativaProyectoInversionHelper.SolicitudDocumento	true	"clave (ruta del campo sin ids de fila, p. ej. otros_anexos.archivo), nombre y archivo (base64)"
// @Success 201 {object} iniciativaProyectoInversionHelper.ReferenciaDocumento
// @Failure 400 Formato no permitido, archivo vacío o más grande de lo permitido
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 El usuario no formula la iniciativa
// @Failure 409 La iniciativa o el submódulo no se pueden editar, o está fuera de fechas
// @Failure 502 Error en el gestor documental
// @router /iniciativas/:id/submodulos/:clave/documentos [post]
func (c *IniciativaProyectoInversionController) SubirDocumento() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	var solicitud iniciativaProyectoInversionHelper.SolicitudDocumento
	if !c.leerCuerpo(&solicitud) {
		return
	}
	solicitud.Actor = actor
	referencia, err := servicioIniciativas().SubirDocumento(c.Ctx.Input.Param(":id"), c.Ctx.Input.Param(":clave"), solicitud)
	c.responder(http.StatusCreated, referencia, err)
}

// AgregarObservacion ...
// @Title AgregarObservacion
// @Description Publica una observación en el historial del submódulo y lo deja Con observaciones; su versión cambia, así que un veredicto dado sobre la versión anterior responde 409. Publican el Jefe, con la iniciativa Por aprobar, y la OAP, con la iniciativa En revisión OAP; en los demás estados nadie publica. Con el último veredicto de la OAP la iniciativa cambia de estado sola: va en estado_iniciativa
// @Param	id	path	string	true	"Id de la iniciativa"
// @Param	clave	path	string	true	"Clave del submódulo"
// @Param	body	body	iniciativaProyectoInversionHelper.SolicitudObservacion	true	"texto"
// @Success 201 {object} iniciativaProyectoInversionHelper.SubmoduloVista
// @Failure 400 Solicitud inválida
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 El usuario no actúa en el carril de este estado
// @Failure 409 El estado de la iniciativa o del submódulo no permite observar, o está fuera de fechas
// @router /iniciativas/:id/submodulos/:clave/observaciones [post]
func (c *IniciativaProyectoInversionController) AgregarObservacion() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	var solicitud iniciativaProyectoInversionHelper.SolicitudObservacion
	if !c.leerCuerpo(&solicitud) {
		return
	}
	solicitud.Actor = actor
	submodulo, err := servicioIniciativas().AgregarObservacion(c.Ctx.Input.Param(":id"), c.Ctx.Input.Param(":clave"), solicitud)
	c.responder(http.StatusCreated, submodulo, err)
}

// RevisarSubmodulo ...
// @Title RevisarSubmodulo
// @Description La OAP aprueba el submódulo (veredicto Aprobado) mientras revisa la iniciativa. El veredicto Con observaciones se da con POST .../observaciones. Con el último veredicto la iniciativa cambia de estado sola: va en estado_iniciativa
// @Param	id	path	string	true	"Id de la iniciativa"
// @Param	clave	path	string	true	"Clave del submódulo"
// @Param	body	body	iniciativaProyectoInversionHelper.SolicitudRevisarSubmodulo	true	"version (la consultada)"
// @Success 200 {object} iniciativaProyectoInversionHelper.SubmoduloVista
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 El usuario no es de la OAP
// @Failure 409 La iniciativa no está En revisión OAP, el submódulo no está formulado o cambió desde que se consultó, o está fuera de fechas
// @router /iniciativas/:id/submodulos/:clave/revision [put]
func (c *IniciativaProyectoInversionController) RevisarSubmodulo() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	var solicitud iniciativaProyectoInversionHelper.SolicitudRevisarSubmodulo
	if !c.leerCuerpo(&solicitud) {
		return
	}
	solicitud.Actor = actor
	submodulo, err := servicioIniciativas().RevisarSubmodulo(c.Ctx.Input.Param(":id"), c.Ctx.Input.Param(":clave"), solicitud)
	c.responder(http.StatusOK, submodulo, err)
}

// EjecutarAccion ...
// @Title EjecutarAccion
// @Description Cambia el estado general de la iniciativa con una acción del carril del usuario. Al rechazar, el motivo queda en la iniciativa y la vista general lo trae (motivo_rechazo) mientras está Rechazada
// @Param	id	path	string	true	"Id de la iniciativa"
// @Param	accion	path	string	true	"enviar | aprobar | devolver | iniciar-revision | rechazar | retractar-rechazo"
// @Param	body	body	iniciativaProyectoInversionHelper.SolicitudAccion	true	"al rechazar, motivo"
// @Success 200 {object} iniciativaProyectoInversionHelper.ResumenIniciativa
// @Failure 400 La acción no existe o falta el motivo del rechazo
// @Failure 401 Falta el token de la sesión o no es válido
// @Failure 403 El usuario no actúa en el carril de la acción
// @Failure 409 La acción no se permite en el estado actual, otra solicitud cambió el estado de la iniciativa o está fuera de fechas
// @router /iniciativas/:id/acciones/:accion [put]
func (c *IniciativaProyectoInversionController) EjecutarAccion() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	actor, ok := c.actor()
	if !ok {
		return
	}
	var solicitud iniciativaProyectoInversionHelper.SolicitudAccion
	if !c.leerCuerpo(&solicitud) {
		return
	}
	solicitud.Actor = actor
	resumen, err := servicioIniciativas().EjecutarAccion(c.Ctx.Input.Param(":id"), c.Ctx.Input.Param(":accion"), solicitud)
	c.responder(http.StatusOK, resumen, err)
}

// ObtenerCatalogo ...
// @Title ObtenerCatalogo
// @Description Elementos de un catálogo de las iniciativas (procesos, productos, municipios...)
// @Param	nombre	path	string	true	"Nombre del catálogo"
// @Param	padre	query	string	false	"Código del padre para filtrar (p. ej. departamento de los municipios)"
// @Success 200 {object} []iniciativaProyectoInversionHelper.ItemCatalogo
// @Failure 401 Falta el token de la sesión o no es válido
// @router /catalogos/:nombre [get]
func (c *IniciativaProyectoInversionController) ObtenerCatalogo() {
	defer helpers.ErrorController(c.Controller, "IniciativaProyectoInversionController")
	if _, ok := c.actor(); !ok {
		return
	}
	items, err := servicioIniciativas().Catalogo(c.Ctx.Input.Param(":nombre"), c.GetString("padre"))
	c.responder(http.StatusOK, items, err)
}

// actor identifica a quien hace la solicitud por el token de su sesión (encabezado Authorization),
// con el usuario que el middleware de auditoría de utils_oas validó y dejó en el contexto. Si no se
// puede, responde el error (401 sin token válido) y devuelve false.
func (c *IniciativaProyectoInversionController) actor() (iniciativaProyectoInversionHelper.Actor, bool) {
	var dueno *iniciativaProyectoInversionHelper.DuenoToken
	if usuario, ok := auditoria.UsuarioDe(c.Ctx.Request.Context()); ok {
		validado := iniciativaProyectoInversionHelper.NuevoDuenoToken(usuario.Documento, usuario.Email, usuario.Role)
		dueno = &validado
	}
	actor, err := iniciativaProyectoInversionHelper.Identificar(dueno)
	if err != nil {
		c.responder(0, nil, err)
		return actor, false
	}
	return actor, true
}

// leerCuerpo decodifica el JSON del cuerpo; si es inválido responde 400.
func (c *IniciativaProyectoInversionController) leerCuerpo(destino interface{}) bool {
	if err := json.Unmarshal(c.Ctx.Input.RequestBody, destino); err != nil {
		logs.Warn("IniciativaProyectoInversionController: %s %s: el cuerpo no es un JSON válido: %v", c.Ctx.Request.Method, c.Ctx.Request.URL.Path, err)
		c.escribir(http.StatusBadRequest, false, "No fue posible procesar la solicitud. Recargue la página e intente de nuevo.", nil)
		return false
	}
	return true
}

// responder escribe el sobre { Success, Status, Message, Data } con el código
// HTTP real. Los errores de validación van en Data. Message es lo que ve el
// usuario; la causa técnica del error (Detalle) solo va al log.
func (c *IniciativaProyectoInversionController) responder(statusExito int, data interface{}, err error) {
	if err != nil {
		negocio := iniciativaProyectoInversionHelper.ComoErrorNegocio(err)
		if negocio.Detalle != "" {
			registrar := logs.Warn
			if negocio.Status >= http.StatusInternalServerError {
				registrar = logs.Error
			}
			registrar("IniciativaProyectoInversionController: %s %s -> %d: %s", c.Ctx.Request.Method, c.Ctx.Request.URL.Path, negocio.Status, negocio.Detalle)
		}
		var detalle interface{}
		if len(negocio.Errores) > 0 {
			detalle = negocio.Errores
		}
		c.escribir(negocio.Status, false, negocio.Mensaje, detalle)
		return
	}
	c.escribir(statusExito, true, "Successful", data)
}

func (c *IniciativaProyectoInversionController) escribir(status int, exito bool, mensaje string, data interface{}) {
	c.Ctx.Output.SetStatus(status)
	c.Data["json"] = map[string]interface{}{
		"Success": exito,
		"Status":  strconv.Itoa(status),
		"Message": mensaje,
		"Data":    data,
	}
	c.ServeJSON()
}
