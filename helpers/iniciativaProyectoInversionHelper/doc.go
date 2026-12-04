// Package iniciativaProyectoInversionHelper implementa la formulación de las iniciativas para proyectos
// de inversión a partir de plantillas armadas en Construcción, y sus fechas de formulación.
//
// Una iniciativa es un plan de tipo IPI_SP (formato: false) que apunta a su
// plantilla (formato_id). La plantilla define los submódulos y sus campos en
// subgrupo/subgrupo_detalle; los datos de cada submódulo se guardan en planes_crud
// como un JSON legible, en la colección submodulo_iniciativa (un documento por
// iniciativa y submódulo).
//
// Organización:
//   - modelo.go              tipos de la definición, los submódulos y las respuestas
//   - crud.go                cliente HTTP de planes_crud (revisa códigos de respuesta)
//   - definicion.go          lectura del árbol de la plantilla, con caché
//   - catalogos.go           catálogos (colección general elemento_catalogo), con caché
//   - sedes.go               catálogo de sedes, que sale de Oikos
//   - instrumentos.go        catálogos del Plan Distrital de Desarrollo, del Plan Estratégico de Desarrollo y del Plan Indicativo, que salen de esos planes
//   - normalizacion.go       limpieza de datos y cálculo de campos calculados
//   - validacion.go          reglas por tipo de campo, espejos y referencias
//   - estados.go             tipo de plan, estados de la iniciativa y de los submódulos, y sus transiciones
//   - permisos.go            roles, carriles y qué puede hacer cada usuario en cada estado
//   - fechas.go              fechas de formulación de cada unidad: qué registro la rige y si hoy formula
//   - fechas_habilitacion.go habilitar y consultar las fechas de formulación
//   - servicio.go            el servicio, su configuración y sus dependencias
//   - contexto.go            carga de una iniciativa (plan, plantilla, estado y submódulos)
//   - creacion.go            plantillas disponibles y creación de iniciativas
//   - listado.go             listado de iniciativas del usuario
//   - resumen.go             vista general de una iniciativa y su definición
//   - submodulos.go          consultar y guardar un submódulo, y lo que cambia al guardarlo
//   - revision.go            veredicto «Aprobado» de la OAP y cierre automático de la revisión
//   - acciones.go            acciones sobre el estado general (enviar, aprobar, devolver...)
//   - observaciones.go       historial de observaciones de cada submódulo
//   - documentos.go          anexos en el gestor documental
//   - destinatarios.go       quiénes reciben las notificaciones de cada estado
//   - reporte.go             reporte en PDF de la iniciativa aprobada (datos en armado_reporte.go)
//   - unidades.go            unidades del usuario (Terceros y Oikos)
//   - errores.go             errores con el mensaje para el usuario y el detalle para el log
//   - valores.go             lectura segura de valores JSON y armado de rutas
//
// Este paquete no modifica ni depende de los flujos de Formulación.
package iniciativaProyectoInversionHelper
