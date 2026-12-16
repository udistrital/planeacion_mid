package iniciativaProyectoInversionHelper

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Quién hace cada solicitud. El actor no lo dice el navegador: sale del token de la sesión, el que
// el cliente manda en el encabezado Authorization. El servidor de autenticación (userinfo) valida
// el token y dice de quién es (su correo y los roles del token); con el correo, autenticacion_mid
// da su documento y sus demás roles, como al iniciar sesión. Los roles del actor son los de las dos
// fuentes sin los internos (los que llevan «/»), los mismos con los que el cliente arma la sesión.

const mensajeSesionInvalida = "Su sesión no es válida o venció. Vuelva a iniciar sesión."

// errorNoAutenticado se usa cuando la solicitud no trae un token válido.
func errorNoAutenticado(formato string, args ...interface{}) *ErrorNegocio {
	return nuevoError(http.StatusUnauthorized, "%s", mensajeSesionInvalida).conDetalle(formato, args...)
}

// DuenoToken es lo que el servidor de autenticación dice del dueño de un token válido.
type DuenoToken struct {
	Correo string
	Roles  []string
}

// FuenteTokens valida un token y dice de quién es (la implementa ClienteInfoUsuario).
type FuenteTokens interface {
	DuenoDe(token string) (DuenoToken, error)
}

// ClienteInfoUsuario consulta el userinfo del servidor de autenticación (OpenID Connect).
type ClienteInfoUsuario struct {
	url  string
	http *http.Client
}

// NuevoClienteInfoUsuario crea el cliente con la URL completa de userinfo.
func NuevoClienteInfoUsuario(url string) *ClienteInfoUsuario {
	return &ClienteInfoUsuario{url: strings.TrimSpace(url), http: &http.Client{Timeout: 30 * time.Second}}
}

// DuenoDe valida el token en userinfo. Si el servidor lo rechaza, responde 401.
func (c *ClienteInfoUsuario) DuenoDe(token string) (DuenoToken, error) {
	if c.url == "" {
		return DuenoToken{}, errorConfiguracion("falta AutenticacionUserinfoUrl (AUTENTICACION_USERINFO_URL) en conf/app.conf")
	}
	solicitud, err := http.NewRequest(http.MethodGet, c.url, nil)
	if err != nil {
		return DuenoToken{}, errorConfiguracion("AutenticacionUserinfoUrl no es una URL válida: %v", err)
	}
	solicitud.Header.Set("Accept", "application/json")
	solicitud.Header.Set("Authorization", "Bearer "+token)
	respuesta, err := c.http.Do(solicitud)
	if err != nil {
		return DuenoToken{}, errorServicio("no se pudo conectar con el servidor de autenticación: %v", err)
	}
	defer respuesta.Body.Close()
	switch respuesta.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		return DuenoToken{}, errorNoAutenticado("el servidor de autenticación rechazó el token (HTTP %d)", respuesta.StatusCode)
	default:
		return DuenoToken{}, errorServicio("el servidor de autenticación respondió HTTP %d en userinfo", respuesta.StatusCode)
	}
	var info struct {
		Email string          `json:"email"`
		Sub   string          `json:"sub"`
		Role  json.RawMessage `json:"role"`
	}
	if err := json.NewDecoder(respuesta.Body).Decode(&info); err != nil {
		return DuenoToken{}, errorServicio("respuesta inesperada de userinfo: %v", err)
	}
	correo := strings.TrimSpace(info.Email)
	if correo == "" && strings.Contains(info.Sub, "@") {
		correo = strings.TrimSpace(info.Sub)
	}
	if correo == "" {
		return DuenoToken{}, errorNoAutenticado("userinfo no trae el correo del usuario (sub %q)", info.Sub)
	}
	return DuenoToken{Correo: correo, Roles: rolesDelClaim(info.Role)}, nil
}

// rolesDelClaim lee el claim role de userinfo, que llega como lista o como texto separado por comas.
func rolesDelClaim(crudo json.RawMessage) []string {
	var lista []string
	if json.Unmarshal(crudo, &lista) == nil {
		return lista
	}
	var texto string
	if json.Unmarshal(crudo, &texto) == nil {
		return strings.Split(texto, ",")
	}
	return nil
}

// Sesiones da el actor de cada token y lo guarda en memoria un tiempo, para no consultar los dos
// servicios en cada solicitud. Solo guarda los aciertos, por el hash del token.
type Sesiones struct {
	tokens   FuenteTokens
	usuarios FuenteRolesUsuario
	duracion time.Duration
	ahora    func() time.Time

	mu      sync.Mutex
	actores map[[sha256.Size]byte]actorEnCache
}

type actorEnCache struct {
	actor Actor
	vence time.Time
}

// NuevasSesiones crea las sesiones con las dos fuentes y el tiempo que se guarda cada actor.
func NuevasSesiones(tokens FuenteTokens, usuarios FuenteRolesUsuario, duracion time.Duration) *Sesiones {
	return &Sesiones{tokens: tokens, usuarios: usuarios, duracion: duracion, ahora: time.Now, actores: map[[sha256.Size]byte]actorEnCache{}}
}

// ActorDe devuelve el dueño del token del encabezado Authorization («Bearer <token>»): 401 si falta
// o no es válido, y 403 si el usuario no tiene documento o roles en el sistema.
func (s *Sesiones) ActorDe(autorizacion string) (Actor, error) {
	token := tokenDe(autorizacion)
	if token == "" {
		return Actor{}, errorNoAutenticado("la solicitud no trae el encabezado Authorization con un token Bearer")
	}
	clave := sha256.Sum256([]byte(token))
	ahora := s.ahora()
	s.mu.Lock()
	guardado, existe := s.actores[clave]
	s.mu.Unlock()
	if existe && ahora.Before(guardado.vence) {
		return guardado.actor, nil
	}

	dueno, err := s.tokens.DuenoDe(token)
	if err != nil {
		return Actor{}, err
	}
	usuario, err := s.usuarios.UsuarioDe(dueno.Correo)
	if err != nil {
		return Actor{}, err
	}
	actor := Actor{Usuario: strings.TrimSpace(usuario.Documento), Roles: rolesDelSistema(dueno.Roles, usuario.Roles)}
	if actor.Usuario == "" || len(actor.Roles) == 0 {
		return Actor{}, errorProhibido("Su usuario no tiene documento o roles registrados en el sistema. Comuníquese con el administrador del sistema.").
			conDetalle("autenticacion_mid no da documento o roles para %s (documento %q, %d roles)", dueno.Correo, usuario.Documento, len(actor.Roles))
	}

	s.mu.Lock()
	for otra, actorGuardado := range s.actores {
		if !ahora.Before(actorGuardado.vence) {
			delete(s.actores, otra)
		}
	}
	s.actores[clave] = actorEnCache{actor: actor, vence: ahora.Add(s.duracion)}
	s.mu.Unlock()
	return actor, nil
}

// tokenDe extrae el token de «Bearer <token>»; "" si el encabezado no tiene esa forma.
func tokenDe(autorizacion string) string {
	partes := strings.Fields(autorizacion)
	if len(partes) != 2 || !strings.EqualFold(partes[0], "Bearer") {
		return ""
	}
	return partes[1]
}

// rolesDelSistema une los roles de las fuentes, sin repetir y sin los internos (los que llevan «/»).
func rolesDelSistema(fuentes ...[]string) []string {
	roles := []string{}
	for _, fuente := range fuentes {
		for _, rol := range fuente {
			if rol = strings.TrimSpace(rol); rol != "" && !strings.Contains(rol, "/") && !contiene(roles, rol) {
				roles = append(roles, rol)
			}
		}
	}
	return roles
}

// Identificar devuelve quién hace la solicitud según el encabezado Authorization (ver Sesiones).
func (s *Servicio) Identificar(autorizacion string) (Actor, error) {
	if s.sesiones == nil {
		return Actor{}, errorConfiguracion("el servicio de iniciativas no tiene con qué validar las sesiones")
	}
	return s.sesiones.ActorDe(autorizacion)
}
