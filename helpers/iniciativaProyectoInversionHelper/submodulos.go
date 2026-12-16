package iniciativaProyectoInversionHelper

import (
	"strings"

	"github.com/astaxie/beego/logs"
)

// ObtenerSubmodulo devuelve el submódulo, sus errores vigentes y los datos de los
// submódulos de los que depende (para armar espejos y referencias), a quien puede consultar la
// iniciativa (403 si no).
func (s *Servicio) ObtenerSubmodulo(iniciativaID, clave string, actor Actor) (*SubmoduloConRelacionadas, error) {
	ctx, _, err := s.iniciativaParaConsultar(iniciativaID, actor)
	if err != nil {
		return nil, err
	}
	nodo, documento, err := ctx.submodulo(clave)
	if err != nil {
		return nil, err
	}
	iniciativa := ctx.datosIniciativa()
	vista, err := s.vista(*documento, s.validador.ValidarSubmodulo(nodo, iniciativa))
	if err != nil {
		return nil, err
	}
	relacionadas := map[string]Datos{}
	for dependencia := range dependenciasDe(nodo) {
		relacionadas[dependencia] = iniciativa[dependencia]
	}
	if catalogos := catalogosEspejadosDe(nodo); len(catalogos) > 0 {
		filas := Datos{}
		for nombre := range catalogos {
			catalogo, err := s.catalogos.Catalogo(nombre)
			if err != nil {
				// El formulario se muestra igual; la tabla queda sin filas y el validador avisa.
				logs.Warn("iniciativaProyectoInversion: no se pudo consultar el catálogo %s para el submódulo %s: %v", nombre, clave, err)
				continue
			}
			filas[nombre] = filasDeCatalogo(catalogo)
		}
		relacionadas[claveRelacionadasCatalogo] = filas
	}
	return &SubmoduloConRelacionadas{Submodulo: *vista, Relacionadas: relacionadas}, nil
}

// catalogosEspejadosDe devuelve los catálogos de los que salen las filas de algún espejo del
// submódulo (espejo_de "catalogo.<nombre>").
func catalogosEspejadosDe(submodulo *Nodo) map[string]bool {
	catalogos := map[string]bool{}
	var recorrer func(nodos []*Nodo)
	recorrer = func(nodos []*Nodo) {
		for _, nodo := range nodos {
			if nombre, esCatalogo := catalogoDeRuta(nodo.Dato.EspejoDe); esCatalogo {
				catalogos[nombre] = true
			}
			recorrer(nodo.Hijos)
		}
	}
	recorrer(submodulo.Hijos)
	return catalogos
}

// GuardarSubmodulo guarda los datos aunque tengan errores (borrador). El submódulo
// queda Formulado solo si no tiene errores; si no, Formulando (con información) o Sin
// formular (vacío). La iniciativa pasa de Sin formular a En formulación con la primera
// información. Responde 409 si el estado no deja editarla, si el submódulo está aprobado, si
// otra persona lo cambió desde que se consultó o si está fuera de las fechas de su unidad, y 403
// si el usuario no la formula.
func (s *Servicio) GuardarSubmodulo(iniciativaID, clave string, solicitud SolicitudGuardarSubmodulo) (*SubmoduloVista, error) {
	ctx, nodo, documento, err := s.submoduloParaEditar(iniciativaID, clave, solicitud.Actor)
	if err != nil {
		return nil, err
	}

	datos := s.normalizador.Normalizar(nodo, solicitud.Datos)
	iniciativa := ctx.datosIniciativa()
	iniciativa[clave] = datos
	errores := s.validador.ValidarSubmodulo(nodo, iniciativa)
	conInformacion := tieneInformacion(nodo.Hijos, datos)
	estado, err := s.sistema.EstadoSubmodulo(EstadoTrasGuardar(errores, conInformacion))
	if err != nil {
		return nil, err
	}
	guardada, err := s.repo.ActualizarSubmodulo(documento.ID, CambiosSubmodulo{
		Version:           solicitud.Version,
		Datos:             &datos,
		EstadoSubmoduloID: estado.ID,
	})
	if err != nil {
		return nil, err
	}

	s.revalidarDependientes(ctx, clave, iniciativa)
	s.actualizarEstadoIniciativa(ctx, conInformacion)
	s.actualizarNombrePlan(ctx, nodo, datos)
	return s.vista(*guardada, errores)
}

// submoduloParaEditar carga la iniciativa y el submódulo que el usuario quiere guardar o al que
// quiere subir un anexo: el estado debe dejar editarla, el usuario debe formularla (su carril y su
// unidad), la unidad debe estar dentro de sus fechas y el submódulo no puede estar aprobado.
func (s *Servicio) submoduloParaEditar(iniciativaID, clave string, actor Actor) (*contextoIniciativa, *Nodo, *SubmoduloIniciativa, error) {
	q, err := s.solicitante(actor)
	if err != nil {
		return nil, nil, nil, err
	}
	ctx, err := s.cargarIniciativa(iniciativaID)
	if err != nil {
		return nil, nil, nil, err
	}
	carril := tareasPorEstado[ctx.estado.Codigo].editar
	if carril == nil {
		return nil, nil, nil, errorConflicto("La iniciativa está «%s»; no se puede editar.", ctx.estado.Nombre)
	}
	if _, err := s.autorizar(q, ctx, carril); err != nil {
		return nil, nil, nil, err
	}
	nodo, documento, err := ctx.submodulo(clave)
	if err != nil {
		return nil, nil, nil, err
	}
	estado, err := s.sistema.EstadoSubmoduloPorID(documento.EstadoSubmoduloID)
	if err != nil {
		return nil, nil, nil, err
	}
	if estado.Codigo == EstadoSubmoduloAprobado {
		return nil, nil, nil, errorConflicto("El submódulo está aprobado; no se puede editar.")
	}
	return ctx, nodo, documento, nil
}

// revalidarDependientes devuelve a Formulando (o a Sin formular, si están vacíos) los
// submódulos que dependen del que cambió y dejaron de ser válidos (p. ej. Objetivos si se
// agregó una causa). Los que ya estaban sin formular o formulando no cambian, y los aprobados
// tampoco: nadie los edita, y quien revisa decide si los vuelve a observar. Si falla, el guardado
// ya quedó: solo se avisa en el log, y Enviar vuelve a validarlos (exigirSubmodulosValidos).
func (s *Servicio) revalidarDependientes(ctx *contextoIniciativa, cambiada string, iniciativa map[string]Datos) {
	estados := map[string]Estado{}
	for _, codigo := range []string{EstadoSubmoduloSinFormular, EstadoSubmoduloFormulando, EstadoSubmoduloAprobado} {
		estado, err := s.sistema.EstadoSubmodulo(codigo)
		if err != nil {
			logs.Warn("iniciativaProyectoInversion: no se revalidaron los submódulos que dependen de %s en la iniciativa %s: %v", cambiada, ctx.plan.ID, err)
			return
		}
		estados[codigo] = estado
	}
	sinFormular, formulando, aprobado := estados[EstadoSubmoduloSinFormular], estados[EstadoSubmoduloFormulando], estados[EstadoSubmoduloAprobado]
	for _, nodo := range ctx.definicion.Submodulos() {
		clave := nodo.Clave()
		documento, existe := ctx.submodulos[clave]
		if clave == cambiada || !existe || !dependenciasDe(nodo)[cambiada] {
			continue
		}
		if actual := documento.EstadoSubmoduloID; actual == sinFormular.ID || actual == formulando.ID || actual == aprobado.ID {
			continue
		}
		if len(s.validador.ValidarSubmodulo(nodo, iniciativa)) == 0 {
			continue
		}
		nuevo := sinFormular
		if tieneInformacion(nodo.Hijos, iniciativa[clave]) {
			nuevo = formulando
		}
		cambios := CambiosSubmodulo{Version: documento.Version, EstadoSubmoduloID: nuevo.ID}
		if _, err := s.repo.ActualizarSubmodulo(documento.ID, cambios); err != nil {
			logs.Warn("iniciativaProyectoInversion: no se pudo marcar el submódulo %s como %s: %v", clave, nuevo.Nombre, err)
		}
	}
}

// actualizarEstadoIniciativa pasa la iniciativa de Sin formular a En formulación cuando un
// submódulo se guarda con información. Si otra solicitud ya cambió el estado (p. ej. otro guardado
// simultáneo), no hace nada. Si falla, el guardado del submódulo ya quedó: solo se avisa en el log,
// y se vuelve a intentar en el siguiente guardado.
func (s *Servicio) actualizarEstadoIniciativa(ctx *contextoIniciativa, conInformacion bool) {
	destino := EstadoIniciativaTrasGuardar(ctx.estado.Codigo, conInformacion)
	if destino == "" {
		return
	}
	if _, err := s.cambiarEstado(ctx, destino, ""); err != nil && !esConflicto(err) {
		logs.Warn("iniciativaProyectoInversion: no se pudo pasar la iniciativa %s a %s: %v", ctx.plan.ID, destino, err)
	}
}

// actualizarNombrePlan copia al plan el valor del campo marcado con nombre_plan. Cambia solo el
// nombre, sin reenviar el plan completo.
func (s *Servicio) actualizarNombrePlan(ctx *contextoIniciativa, submodulo *Nodo, datos Datos) {
	for _, hijo := range submodulo.Hijos {
		if !hijo.Dato.NombrePlan {
			continue
		}
		nombre := strings.TrimSpace(textoPlano(datos[hijo.Clave()]))
		if nombre == "" || nombre == ctx.plan.Nombre {
			return
		}
		if err := s.repo.ModificarPlan(ctx.plan.ID, CambiosPlan{Nombre: nombre}); err != nil {
			logs.Warn("iniciativaProyectoInversion: no se pudo actualizar el nombre del plan %s: %v", ctx.plan.ID, err)
			return
		}
		ctx.plan.Nombre = nombre
		return
	}
}

// vista arma la respuesta de un submódulo: su estado, sus datos, su historial de observaciones (nunca
// nil), su versión y los errores de validación indicados.
func (s *Servicio) vista(documento SubmoduloIniciativa, errores []ErrorCampo) (*SubmoduloVista, error) {
	estado, err := s.sistema.EstadoSubmoduloPorID(documento.EstadoSubmoduloID)
	if err != nil {
		return nil, err
	}
	datos := documento.Datos
	if datos == nil {
		datos = Datos{}
	}
	observaciones := documento.Observaciones
	if observaciones == nil {
		observaciones = []Observacion{}
	}
	return &SubmoduloVista{
		Estado:        estado,
		Datos:         datos,
		Observaciones: observaciones,
		Version:       documento.Version,
		Errores:       errores,
	}, nil
}

// dependenciasDe devuelve los submódulos de los que lee datos un submódulo
// (por espejo_de, opciones_desde absolutos o un calculado con desde).
func dependenciasDe(submodulo *Nodo) map[string]bool {
	dependencias := map[string]bool{}
	var recorrer func(nodos []*Nodo)
	recorrer = func(nodos []*Nodo) {
		for _, nodo := range nodos {
			for _, ruta := range []string{nodo.Dato.EspejoDe, nodo.Dato.OpcionesDesde, nodo.Dato.Desde} {
				if ruta == "" || strings.HasPrefix(ruta, prefijoOrigen) || strings.HasPrefix(ruta, prefijoCatalogo) {
					continue
				}
				if otra := strings.SplitN(ruta, ".", 2)[0]; otra != submodulo.Clave() {
					dependencias[otra] = true
				}
			}
			recorrer(nodo.Hijos)
		}
	}
	recorrer(submodulo.Hijos)
	return dependencias
}
