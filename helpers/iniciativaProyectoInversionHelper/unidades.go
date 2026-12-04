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

// FuenteUnidades consulta Terceros y Oikos.
type FuenteUnidades interface {
	// TerceroDe devuelve el id del tercero con ese documento, o 0 si no existe.
	TerceroDe(documento string) (int, error)
	VinculacionesActivas(terceroID int) ([]VinculacionTercero, error)
	NombreDependencia(dependenciaID int) (string, error)
}

// cargosConUnidad son los cargos con los que Formulación reconoce la unidad de un
// usuario (GET /v1/formulacion/vinculacion_tercero): vicerrector académico (319),
// jefe de oficina (312), asistente de dependencia (320) y administrativo de
// planta (300). Si Formulación cambia esa lista, hay que cambiarla aquí también.
var cargosConUnidad = map[int]bool{319: true, 312: true, 320: true, 300: true}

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
// iniciativa nueva. Lista vacía si no tiene ninguna.
func (s *Servicio) UnidadesDe(documento string) ([]Unidad, error) {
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

// idsDe devuelve los ids de las dependencias de las vinculaciones activas del usuario con los
// cargos de cargosConUnidad, sin repetir y en el orden de sus vinculaciones.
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
	vistas := map[int]bool{}
	for _, vinculacion := range vinculaciones {
		dependencia := vinculacion.DependenciaID
		if !cargosConUnidad[vinculacion.CargoID] || dependencia == 0 || vistas[dependencia] {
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
// Cliente HTTP de Terceros y Oikos
// ---------------------------------------------------------------------------

// ClienteUnidades implementa FuenteUnidades con HTTP; también da al servicio de iniciativas
// el nombre de las personas (FuenteNombreTercero), el de las dependencias
// (FuenteNombreDependencia) y los correos de las notificaciones (FuentePersonas). Trata como
// error cualquier respuesta distinta de 200.
type ClienteUnidades struct {
	terceros string
	oikos    string
	http     *http.Client
}

// NuevoClienteUnidades crea el cliente. Los hosts incluyen el esquema, como en conf/app.conf.
func NuevoClienteUnidades(hostTerceros, hostOikos string) *ClienteUnidades {
	return &ClienteUnidades{
		terceros: strings.TrimSuffix(hostTerceros, "/"),
		oikos:    strings.TrimSuffix(hostOikos, "/"),
		http:     &http.Client{Timeout: 30 * time.Second},
	}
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
// vinculación activa con un cargo de cargosConUnidad: las personas para las que es una de sus
// unidades. Sin repetir y en el orden de las vinculaciones.
func (c *ClienteUnidades) CorreosDeUnidad(dependenciaID string) ([]string, error) {
	id, err := strconv.Atoi(strings.TrimSpace(dependenciaID))
	if err != nil {
		return nil, errorConfiguracion("la dependencia %q no es un id de Oikos", dependenciaID)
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
		if !cargosConUnidad[vinculacion.CargoID] || vinculacion.TerceroPrincipalID == nil {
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
