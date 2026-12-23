package iniciativaProyectoInversionHelper

import (
	"net/http"
	"strings"
)

// Quién hace cada solicitud. El actor no lo dice el navegador: sale del token de la sesión, el que
// el cliente manda en el encabezado Authorization. El middleware de auditoría de utils_oas valida
// ese token en el servidor de autenticación (userinfo) y deja en el contexto de la solicitud de
// quién es (su correo y los roles del token); con el correo, autenticacion_mid da su documento y
// sus demás roles, como al iniciar sesión. Los roles del actor son los de las dos fuentes sin los
// internos (los que llevan «/»), los mismos con los que el cliente arma la sesión.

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

// NuevoDuenoToken arma el dueño del token con el correo y el claim role del userinfo, que llega
// como texto separado por comas.
func NuevoDuenoToken(correo, roles string) DuenoToken {
	return DuenoToken{Correo: strings.TrimSpace(correo), Roles: strings.Split(roles, ",")}
}

// Identificar devuelve quién hace la solicitud. dueno es el usuario que el middleware de auditoría
// validó; nil si la solicitud no trae token o el token no es válido (401). Sin correo, o si el
// usuario no tiene documento o roles en el sistema, responde 403: el token es válido. El documento y
// los roles de autenticacion_mid salen de la caché de roles (CacheRoles), que no guarda las fallas.
func (s *Servicio) Identificar(dueno *DuenoToken) (Actor, error) {
	if dueno == nil {
		return Actor{}, errorNoAutenticado("la solicitud no trae un token válido: el middleware de auditoría no dejó el usuario en el contexto")
	}
	if dueno.Correo == "" {
		// El token es válido: lo que falta es el correo en la cuenta, así que no es una sesión vencida.
		return Actor{}, errorProhibido("Su usuario no tiene correo registrado. Comuníquese con el administrador del sistema.").
			conDetalle("userinfo no trae el correo del usuario")
	}
	if s.roles == nil {
		return Actor{}, errorConfiguracion("el servicio de iniciativas no tiene cliente de autenticacion_mid para identificar al usuario")
	}
	usuario, err := s.roles.UsuarioDe(dueno.Correo)
	if err != nil {
		return Actor{}, err
	}
	actor := Actor{Usuario: strings.TrimSpace(usuario.Documento), Roles: rolesDelSistema(dueno.Roles, usuario.Roles)}
	if actor.Usuario == "" || len(actor.Roles) == 0 {
		return Actor{}, errorProhibido("Su usuario no tiene documento o roles registrados en el sistema. Comuníquese con el administrador del sistema.").
			conDetalle("autenticacion_mid no da documento o roles para %s (documento %q, %d roles)", dueno.Correo, usuario.Documento, len(actor.Roles))
	}
	return actor, nil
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
