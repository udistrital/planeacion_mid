package iniciativaProyectoInversionHelper

import (
	"net/http"
	"strings"
)

// Quién hace cada solicitud. El actor no lo dice el navegador: sale del token de la sesión, el que
// el cliente manda en el encabezado Authorization. El middleware de auditoría de utils_oas valida
// ese token en el servidor de autenticación (userinfo) y deja en el contexto de la solicitud de
// quién es: su documento, su correo y los roles del token. El actor es ese documento con esos roles,
// sin los internos (los que llevan «/»).

const mensajeSesionInvalida = "Su sesión no es válida o venció. Vuelva a iniciar sesión."

// errorNoAutenticado se usa cuando la solicitud no trae un token válido.
func errorNoAutenticado(formato string, args ...interface{}) *ErrorNegocio {
	return nuevoError(http.StatusUnauthorized, "%s", mensajeSesionInvalida).conDetalle(formato, args...)
}

// DuenoToken es lo que el servidor de autenticación dice del dueño de un token válido. El correo
// solo identifica al usuario en el log.
type DuenoToken struct {
	Documento string
	Correo    string
	Roles     []string
}

// NuevoDuenoToken arma el dueño del token con el documento, el correo y el claim role del userinfo,
// que llega como texto separado por comas.
func NuevoDuenoToken(documento, correo, roles string) DuenoToken {
	return DuenoToken{Documento: strings.TrimSpace(documento), Correo: strings.TrimSpace(correo), Roles: strings.Split(roles, ",")}
}

// Identificar devuelve quién hace la solicitud. dueno es el usuario que el middleware de auditoría
// validó; nil si la solicitud no trae token o el token no es válido (401). Si el usuario no tiene
// documento o roles del sistema, responde 403: el token es válido.
func Identificar(dueno *DuenoToken) (Actor, error) {
	if dueno == nil {
		return Actor{}, errorNoAutenticado("la solicitud no trae un token válido: el middleware de auditoría no dejó el usuario en el contexto")
	}
	actor := Actor{Usuario: strings.TrimSpace(dueno.Documento), Roles: rolesDelSistema(dueno.Roles)}
	if actor.Usuario == "" || len(actor.Roles) == 0 {
		return Actor{}, errorProhibido("Su usuario no tiene documento o roles registrados en el sistema. Comuníquese con el administrador del sistema.").
			conDetalle("el userinfo de %q no trae documento o roles del sistema (documento %q, %d roles)", dueno.Correo, dueno.Documento, len(actor.Roles))
	}
	return actor, nil
}

// rolesDelSistema devuelve los roles sin espacios, sin repetir y sin los internos (los que llevan «/»).
func rolesDelSistema(roles []string) []string {
	resultado := []string{}
	for _, rol := range roles {
		if rol = strings.TrimSpace(rol); rol != "" && !strings.Contains(rol, "/") && !contiene(resultado, rol) {
			resultado = append(resultado, rol)
		}
	}
	return resultado
}
