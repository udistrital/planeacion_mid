package iniciativaProyectoInversionHelper

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Unidad es una dependencia (Oikos) en la que el usuario formula iniciativas.
type Unidad struct {
	ID     int    `json:"Id"`
	Nombre string `json:"Nombre"`
}

// VinculacionTercero es la parte de una vinculación de Terceros que se usa aquí.
type VinculacionTercero struct {
	CargoID       int `json:"CargoId"`
	DependenciaID int `json:"DependenciaId"`
}

// FuenteUnidades consulta Terceros, Oikos y Parametros.
type FuenteUnidades interface {
	// TerceroDe devuelve el id del tercero con ese documento, o 0 si no existe.
	TerceroDe(documento string) (int, error)
	VinculacionesActivas(terceroID int) ([]VinculacionTercero, error)
	NombreDependencia(dependenciaID int) (string, error)
	// CargosConUnidad devuelve los ids de los cargos de codigosCargoConUnidad.
	CargosConUnidad() (map[int]bool, error)
}

// codigosCargoConUnidad son los cargos con los que una vinculación de Terceros le da al usuario su
// unidad: jefe de oficina y asistente de dependencia, que es el cargo que deja Gestión de usuarios
// al dar un rol. Son parámetros de tipo tipoParametroCargo en Parametros; su id cambia en cada
// ambiente, así que se buscan por código.
var codigosCargoConUnidad = []string{"JO", "AS_D"}

// tipoParametroCargo es el código del tipo de parámetro de los cargos en Parametros.
const tipoParametroCargo = "C"

// patronDocumento acepta solo letras y números: el documento va dentro de la
// consulta de Terceros (query=Numero:<documento>,...) y una coma o dos puntos
// agregarían condiciones a esa consulta.
var patronDocumento = regexp.MustCompile(`^[0-9A-Za-z]{1,20}$`)

// Unidades resuelve las unidades de un usuario a partir de su documento. Se hace
// en el mid y no en el cliente porque Terceros no acepta peticiones del navegador
// desde cualquier origen (CORS), y así el navegador hace una sola llamada.
type Unidades struct {
	fuente FuenteUnidades
}

// NuevasUnidades arma el servicio con su fuente.
func NuevasUnidades(fuente FuenteUnidades) *Unidades {
	return &Unidades{fuente: fuente}
}

// FuenteUnidadesUsuario da las unidades de un usuario con su nombre (la implementa Unidades).
type FuenteUnidadesUsuario interface {
	De(documento string) ([]Unidad, error)
}

// UnidadesDe devuelve las unidades del usuario con su nombre, entre las que elige la de una
// iniciativa nueva. Lista vacía si no tiene ninguna. Cada usuario consulta solo las suyas: si el
// documento no es el del actor, responde 403.
func (s *Servicio) UnidadesDe(documento string, actor Actor) ([]Unidad, error) {
	q, err := s.solicitante(actor)
	if err != nil {
		return nil, err
	}
	if documento = strings.TrimSpace(documento); documento != q.Usuario {
		return nil, errorProhibido("Solo puede consultar sus propias unidades.").
			conDetalle("el usuario %s pidió las unidades de %q", q.Usuario, documento)
	}
	if s.unidadesConNombre == nil {
		return nil, errorConfiguracion("el servicio de iniciativas no tiene fuente de unidades de usuario")
	}
	return s.unidadesConNombre.De(documento)
}

// De devuelve las unidades del usuario, sin repetir y en el orden de sus
// vinculaciones. Si el documento no tiene tercero o vinculaciones con esos cargos,
// la lista va vacía (no es un error).
func (u *Unidades) De(documento string) ([]Unidad, error) {
	ids, err := u.idsDe(documento)
	if err != nil {
		return nil, err
	}
	unidades := make([]Unidad, 0, len(ids))
	for _, id := range ids {
		nombre, err := u.fuente.NombreDependencia(id)
		if err != nil {
			return nil, err
		}
		unidades = append(unidades, Unidad{ID: id, Nombre: nombre})
	}
	return unidades, nil
}

// DependenciasDe devuelve los ids de las unidades del usuario como texto, igual que la
// dependencia_id de las iniciativas, sin consultar sus nombres.
func (u *Unidades) DependenciasDe(documento string) ([]string, error) {
	ids, err := u.idsDe(documento)
	if err != nil {
		return nil, err
	}
	dependencias := make([]string, 0, len(ids))
	for _, id := range ids {
		dependencias = append(dependencias, strconv.Itoa(id))
	}
	return dependencias, nil
}

// idsDe devuelve los ids de las dependencias de las vinculaciones activas del usuario con un cargo
// de codigosCargoConUnidad, sin repetir y en el orden de sus vinculaciones.
func (u *Unidades) idsDe(documento string) ([]int, error) {
	documento = strings.TrimSpace(documento)
	if !patronDocumento.MatchString(documento) {
		return nil, errorSolicitud("No se pudo identificar su documento. Vuelva a iniciar sesión e intente de nuevo.").
			conDetalle("el documento no cumple el formato: solo letras y números, máximo 20")
	}
	terceroID, err := u.fuente.TerceroDe(documento)
	if err != nil {
		return nil, err
	}
	ids := []int{}
	if terceroID == 0 {
		return ids, nil
	}
	vinculaciones, err := u.fuente.VinculacionesActivas(terceroID)
	if err != nil {
		return nil, err
	}
	cargos, err := u.fuente.CargosConUnidad()
	if err != nil {
		return nil, err
	}
	vistas := map[int]bool{}
	for _, vinculacion := range vinculaciones {
		dependencia := vinculacion.DependenciaID
		if !cargos[vinculacion.CargoID] || dependencia == 0 || vistas[dependencia] {
			continue
		}
		vistas[dependencia] = true
		ids = append(ids, dependencia)
	}
	return ids, nil
}

// CacheDependencias guarda en memoria, por un tiempo, las unidades de cada usuario: se consultan
// en cada escritura (guardar, observar, cambiar el estado) y no cambian a menudo. Las fallas no se
// guardan.
type CacheDependencias struct {
	fuente   FuenteDependenciasUsuario
	duracion time.Duration
	ahora    func() time.Time

	mu       sync.Mutex
	usuarios map[string]dependenciasEnCache
}

type dependenciasEnCache struct {
	ids    []string
	vencen time.Time
}

// NuevaCacheDependencias envuelve la fuente con una caché de la duración indicada.
func NuevaCacheDependencias(fuente FuenteDependenciasUsuario, duracion time.Duration) *CacheDependencias {
	return &CacheDependencias{fuente: fuente, duracion: duracion, ahora: time.Now, usuarios: map[string]dependenciasEnCache{}}
}

// DependenciasDe devuelve las unidades del usuario desde la caché o, si vencieron, desde la fuente.
func (c *CacheDependencias) DependenciasDe(documento string) ([]string, error) {
	c.mu.Lock()
	guardadas, existe := c.usuarios[documento]
	c.mu.Unlock()
	if existe && c.ahora().Before(guardadas.vencen) {
		return guardadas.ids, nil
	}
	ids, err := c.fuente.DependenciasDe(documento)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.usuarios[documento] = dependenciasEnCache{ids: ids, vencen: c.ahora().Add(c.duracion)}
	c.mu.Unlock()
	return ids, nil
}

// ---------------------------------------------------------------------------
// Cliente HTTP de Terceros, Oikos y Parametros
// ---------------------------------------------------------------------------

// ClienteUnidades implementa FuenteUnidades con HTTP; también da al servicio de iniciativas
// el nombre de las personas (FuenteNombreTercero), el de las dependencias
// (FuenteNombreDependencia) y los correos y las dependencias de Planeación de las
// notificaciones (FuentePersonas). Trata como
// error cualquier respuesta distinta de 200. Los ids de los cargos con unidad los busca en
// Parametros la primera vez y los guarda en memoria.
type ClienteUnidades struct {
	terceros   string
	oikos      string
	parametros string
	http       *http.Client

	mu     sync.Mutex
	cargos map[int]bool
}

// NuevoClienteUnidades crea el cliente. Los hosts incluyen el esquema, como en conf/app.conf.
func NuevoClienteUnidades(hostTerceros, hostOikos, hostParametros string) *ClienteUnidades {
	return &ClienteUnidades{
		terceros:   strings.TrimSuffix(hostTerceros, "/"),
		oikos:      strings.TrimSuffix(hostOikos, "/"),
		parametros: strings.TrimSuffix(hostParametros, "/"),
		http:       &http.Client{Timeout: 30 * time.Second},
	}
}

// CargosConUnidad busca en Parametros los ids de los cargos de codigosCargoConUnidad. Los busca la
// primera vez y los guarda; si falla o falta alguno, no guarda nada y la consulta siguiente los
// vuelve a buscar.
func (c *ClienteUnidades) CargosConUnidad() (map[int]bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cargos != nil {
		return c.cargos, nil
	}
	var respuesta struct {
		Success bool   `json:"Success"`
		Message string `json:"Message"`
		Data    []struct {
			ID     int    `json:"Id"`
			Codigo string `json:"CodigoAbreviacion"`
		} `json:"Data"`
	}
	consulta := url.QueryEscape("TipoParametroId__CodigoAbreviacion:" + tipoParametroCargo +
		",CodigoAbreviacion__in:" + strings.Join(codigosCargoConUnidad, "|") + ",Activo:true")
	ruta := c.parametros + "/parametro?query=" + consulta + "&fields=Id,CodigoAbreviacion&limit=0"
	if err := c.obtener("Parametros", ruta, &respuesta); err != nil {
		return nil, err
	}
	if !respuesta.Success {
		return nil, errorServicio("Parametros no respondió los cargos en %s: %s", ruta, respuesta.Message)
	}
	cargos := map[int]bool{}
	encontrados := map[string]bool{}
	for _, cargo := range respuesta.Data {
		if cargo.ID != 0 {
			cargos[cargo.ID] = true
			encontrados[cargo.Codigo] = true
		}
	}
	for _, codigo := range codigosCargoConUnidad {
		if !encontrados[codigo] {
			return nil, errorConfiguracion("Parametros no tiene activo el cargo %s (tipo de parámetro %s), con el que una vinculación de Terceros da la unidad del usuario", codigo, tipoParametroCargo)
		}
	}
	c.cargos = cargos
	return cargos, nil
}

// TerceroDe busca el tercero activo por número de documento.
func (c *ClienteUnidades) TerceroDe(documento string) (int, error) {
	tercero, err := c.terceroActivo(documento)
	if err != nil || tercero == nil {
		return 0, err
	}
	return tercero.ID, nil
}

// NombreTercero devuelve el nombre completo del tercero activo con ese documento. Si el
// documento no tiene tercero, responde error.
func (c *ClienteUnidades) NombreTercero(documento string) (string, error) {
	tercero, err := c.terceroActivo(documento)
	if err != nil {
		return "", err
	}
	if tercero == nil {
		return "", errorNoEncontrado("No se encontró la información solicitada.").conDetalle("el documento no está en Terceros")
	}
	return tercero.NombreCompleto, nil
}

// CorreoTercero devuelve el correo (usuario de WSO2) del tercero activo con ese documento, o "" si
// el documento no tiene tercero o el tercero no tiene correo.
func (c *ClienteUnidades) CorreoTercero(documento string) (string, error) {
	tercero, err := c.terceroActivo(documento)
	if err != nil || tercero == nil {
		return "", err
	}
	return strings.TrimSpace(tercero.UsuarioWSO2), nil
}

// CorreosDeUnidad devuelve el correo (usuario de WSO2) de quienes tienen en la dependencia una
// vinculación activa con un cargo de codigosCargoConUnidad: las personas para las que es una de sus
// unidades. Sin repetir y en el orden de las vinculaciones.
func (c *ClienteUnidades) CorreosDeUnidad(dependenciaID string) ([]string, error) {
	id, err := strconv.Atoi(strings.TrimSpace(dependenciaID))
	if err != nil {
		return nil, errorConfiguracion("la dependencia %q no es un id de Oikos", dependenciaID)
	}
	cargos, err := c.CargosConUnidad()
	if err != nil {
		return nil, err
	}
	var vinculaciones []struct {
		CargoID            int `json:"CargoId"`
		TerceroPrincipalID *struct {
			UsuarioWSO2 string `json:"UsuarioWSO2"`
		} `json:"TerceroPrincipalId"`
	}
	consulta := url.QueryEscape("Activo:true,DependenciaId:" + strconv.Itoa(id))
	if err := c.obtener("Terceros", c.terceros+"/vinculacion?query="+consulta+"&sortby=Id&order=asc&limit=0", &vinculaciones); err != nil {
		return nil, err
	}
	correos := []string{}
	vistos := map[string]bool{}
	for _, vinculacion := range vinculaciones {
		if !cargos[vinculacion.CargoID] || vinculacion.TerceroPrincipalID == nil {
			continue
		}
		correo := strings.TrimSpace(vinculacion.TerceroPrincipalID.UsuarioWSO2)
		if correo != "" && !vistos[correo] {
			vistos[correo] = true
			correos = append(correos, correo)
		}
	}
	return correos, nil
}

// codigoCorreoPlaneacion es el parámetro de SISGPLAN (tipo tipoParametroSisgplan en Parametros) con
// el correo de la Oficina Asesora de Planeación, el que se edita en Gestión de parámetros.
const (
	codigoCorreoPlaneacion = "CORREO_OAP"
	tipoParametroSisgplan  = "P_SISGPLAN"
)

// patronCorreo acepta un correo sin espacios, comas ni dos puntos: va dentro de la consulta de Oikos
// (query=CorreoElectronico:<correo>) y una coma o dos puntos agregarían condiciones a esa consulta.
var patronCorreo = regexp.MustCompile(`^[^\s,:@]+@[^\s,:@]+$`)

// DependenciasPlaneacion devuelve los ids de las dependencias de Oikos que son la Oficina Asesora
// de Planeación: las que tienen el correo del parámetro codigoCorreoPlaneacion, el mismo criterio
// con el que Gestión de usuarios decide quién puede ser asistente de Planeación. Oikos no les da
// código a las dependencias y la OAP puede tener más de una. Se consulta en cada notificación, así
// que un cambio del parámetro se aplica de inmediato.
func (c *ClienteUnidades) DependenciasPlaneacion() ([]string, error) {
	correo, err := c.correoPlaneacion()
	if err != nil {
		return nil, err
	}
	var dependencias []struct {
		ID int `json:"Id"`
	}
	consulta := url.QueryEscape("CorreoElectronico:" + correo)
	if err := c.obtener("Oikos", c.oikos+"/dependencia?query="+consulta+"&fields=Id&limit=0", &dependencias); err != nil {
		return nil, err
	}
	ids := []string{}
	for _, dependencia := range dependencias {
		if dependencia.ID != 0 {
			ids = append(ids, strconv.Itoa(dependencia.ID))
		}
	}
	if len(ids) == 0 {
		return nil, errorConfiguracion("Oikos no tiene ninguna dependencia con el correo %s del parámetro %s: no se sabe a quién avisar en Por revisar OAP", correo, codigoCorreoPlaneacion)
	}
	return ids, nil
}

// correoPlaneacion lee en Parametros el correo de la Oficina Asesora de Planeación. El valor del
// parámetro es un JSON con el correo en Valor.
func (c *ClienteUnidades) correoPlaneacion() (string, error) {
	var respuesta struct {
		Success bool   `json:"Success"`
		Message string `json:"Message"`
		Data    []struct {
			Valor string `json:"Valor"`
		} `json:"Data"`
	}
	consulta := url.QueryEscape("ParametroId.CodigoAbreviacion:" + codigoCorreoPlaneacion +
		",ParametroId.TipoParametroId.CodigoAbreviacion:" + tipoParametroSisgplan + ",Activo:true")
	ruta := c.parametros + "/parametro_periodo?query=" + consulta + "&fields=Valor&limit=0"
	if err := c.obtener("Parametros", ruta, &respuesta); err != nil {
		return "", err
	}
	if !respuesta.Success {
		return "", errorServicio("Parametros no respondió el parámetro %s en %s: %s", codigoCorreoPlaneacion, ruta, respuesta.Message)
	}
	for _, registro := range respuesta.Data {
		var valor struct {
			Valor string `json:"Valor"`
		}
		if json.Unmarshal([]byte(registro.Valor), &valor) != nil {
			continue
		}
		correo := strings.TrimSpace(valor.Valor)
		if patronCorreo.MatchString(correo) {
			return correo, nil
		}
	}
	return "", errorConfiguracion("Parametros no tiene activo el parámetro %s (tipo %s) con un correo válido: es el correo de la Oficina Asesora de Planeación y se edita en Gestión de parámetros", codigoCorreoPlaneacion, tipoParametroSisgplan)
}

// terceroDeTerceros es la parte del tercero que se usa aquí.
type terceroDeTerceros struct {
	ID             int    `json:"Id"`
	NombreCompleto string `json:"NombreCompleto"`
	UsuarioWSO2    string `json:"UsuarioWSO2"`
}

// terceroActivo busca el tercero activo con ese documento, o nil si no hay. Terceros responde
// [{}] cuando no hay resultados. El documento debe cumplir patronDocumento, porque va dentro
// de la consulta.
func (c *ClienteUnidades) terceroActivo(documento string) (*terceroDeTerceros, error) {
	if !patronDocumento.MatchString(documento) {
		return nil, errorFormatoSolicitud("el documento no cumple el formato: solo letras y números, máximo 20")
	}
	var datos []struct {
		TerceroID *terceroDeTerceros `json:"TerceroId"`
	}
	consulta := url.QueryEscape("Numero:" + documento + ",Activo:true")
	if err := c.obtener("Terceros", c.terceros+"/datos_identificacion?query="+consulta, &datos); err != nil {
		return nil, err
	}
	for _, dato := range datos {
		if dato.TerceroID != nil && dato.TerceroID.ID != 0 {
			return dato.TerceroID, nil
		}
	}
	return nil, nil
}

// VinculacionesActivas devuelve todas las vinculaciones activas del tercero.
func (c *ClienteUnidades) VinculacionesActivas(terceroID int) ([]VinculacionTercero, error) {
	var vinculaciones []VinculacionTercero
	consulta := url.QueryEscape("Activo:true,TerceroPrincipalId:" + strconv.Itoa(terceroID))
	ruta := c.terceros + "/vinculacion?query=" + consulta + "&sortby=Id&order=asc&limit=0&fields=CargoId,DependenciaId"
	if err := c.obtener("Terceros", ruta, &vinculaciones); err != nil {
		return nil, err
	}
	return vinculaciones, nil
}

// NombreDependencia devuelve el nombre de la dependencia en Oikos.
func (c *ClienteUnidades) NombreDependencia(dependenciaID int) (string, error) {
	var dependencia struct {
		Nombre string `json:"Nombre"`
	}
	if err := c.obtener("Oikos", c.oikos+"/dependencia/"+strconv.Itoa(dependenciaID), &dependencia); err != nil {
		return "", err
	}
	if dependencia.Nombre == "" {
		return "", errorServicio("Oikos no devolvió el nombre de la dependencia %d", dependenciaID)
	}
	return dependencia.Nombre, nil
}

func (c *ClienteUnidades) obtener(servicio, ruta string, destino interface{}) error {
	respuesta, err := c.http.Get(ruta)
	if err != nil {
		return errorServicio("no se pudo conectar con %s: %v", servicio, err)
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode != http.StatusOK {
		return errorServicio("%s respondió HTTP %d en %s", servicio, respuesta.StatusCode, ruta)
	}
	if err := json.NewDecoder(respuesta.Body).Decode(destino); err != nil {
		return errorServicio("respuesta inesperada de %s en %s: %v", servicio, ruta, err)
	}
	return nil
}
