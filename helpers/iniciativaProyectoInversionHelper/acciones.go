package iniciativaProyectoInversionHelper

import (
	"strings"
	"unicode/utf8"
)

// EjecutarAccion cambia el estado general de la iniciativa con una acción (ver transiciones). La
// ejecuta el carril de la acción, dentro de las fechas de la unidad. Enviar revalida los
// submódulos; rechazar exige el motivo, que queda en el plan junto con el estado.
func (s *Servicio) EjecutarAccion(iniciativaID, accion string, solicitud SolicitudAccion) (*ResumenIniciativa, error) {
	t, existe := transiciones[accion]
	if !existe {
		return nil, errorFormatoSolicitud("la acción %q no existe; las válidas son %s", accion, strings.Join(ordenAcciones, ", "))
	}
	if err := motivoValido(accion, solicitud.Motivo); err != nil {
		return nil, err
	}
	q, err := s.solicitante(solicitud.Actor)
	if err != nil {
		return nil, err
	}
	ctx, err := s.cargarIniciativa(iniciativaID)
	if err != nil {
		return nil, err
	}
	codigos, err := ctx.codigosEstadoSubmodulos(s.sistema)
	if err != nil {
		return nil, err
	}
	destino, motivo := EvaluarAccion(accion, ctx.estado.Codigo, codigos)
	if motivo != "" {
		return nil, errorConflicto("%s", motivo)
	}
	if _, err := s.autorizar(q, ctx, &t.carril); err != nil {
		return nil, err
	}
	if accion == AccionEnviar {
		if err := s.exigirSubmodulosValidos(ctx); err != nil {
			return nil, err
		}
	}
	motivoRechazo := ""
	if accion == AccionRechazar {
		motivoRechazo = strings.TrimSpace(solicitud.Motivo)
	}
	if _, err := s.cambiarEstado(ctx, destino, motivoRechazo); err != nil {
		return nil, err
	}
	return s.Resumen(iniciativaID, q.Actor)
}

// motivoValido exige el motivo al rechazar, con el mismo largo máximo que una observación.
func motivoValido(accion, motivo string) error {
	if accion != AccionRechazar {
		return nil
	}
	motivo = strings.TrimSpace(motivo)
	if motivo == "" {
		return errorSolicitud("Escriba el motivo del rechazo.")
	}
	if utf8.RuneCountInString(motivo) > MaximoTextoObservacion {
		return errorSolicitud("El motivo no puede superar %d caracteres.", MaximoTextoObservacion)
	}
	return nil
}

// cambiarEstado deja la iniciativa en el estado con ese código y devuelve el registro del estado;
// motivoRechazo, si no está vacío, queda como motivo del rechazo. El cambio es condicional: si otra
// solicitud cambió el estado desde que se cargó la iniciativa, responde 409 sin cambiar nada, así
// que de dos decisiones simultáneas solo queda la primera.
func (s *Servicio) cambiarEstado(ctx *contextoIniciativa, codigo, motivoRechazo string) (Estado, error) {
	estado, err := s.sistema.EstadoIniciativa(codigo)
	if err != nil {
		return Estado{}, err
	}
	cambios := CambiosPlan{EstadoPlanIDActual: ctx.plan.EstadoPlanID, EstadoPlanID: estado.ID, MotivoRechazo: motivoRechazo}
	if err := s.repo.ModificarPlan(ctx.plan.ID, cambios); err != nil {
		if esConflicto(err) {
			return Estado{}, errorConflicto("La iniciativa cambió de estado mientras trabajaba en ella. Recargue la página para ver su estado actual.").
				conDetalle("la iniciativa %s ya no estaba «%s» al pasarla a %s", ctx.plan.ID, ctx.estado.Nombre, codigo)
		}
		return Estado{}, err
	}
	ctx.plan.EstadoPlanID = estado.ID
	if motivoRechazo != "" {
		ctx.plan.MotivoRechazo = motivoRechazo
	}
	ctx.estado = estado
	return estado, nil
}

// exigirSubmodulosValidos vuelve a validar los submódulos no aprobados antes de enviar la
// iniciativa, porque el estado guardado puede no estar al día: si al guardar un
// submódulo falló devolver a Formulando uno que depende de él (revalidarDependientes),
// ese sigue Formulado con datos que ya no son válidos. Los aprobados no se revalidan: si una
// corrección los dejó desactualizados, quien revisa decide si los vuelve a observar.
func (s *Servicio) exigirSubmodulosValidos(ctx *contextoIniciativa) error {
	aprobado, err := s.sistema.EstadoSubmodulo(EstadoSubmoduloAprobado)
	if err != nil {
		return err
	}
	iniciativa := ctx.datosIniciativa()
	conPendientes := []string{}
	for _, nodo := range ctx.definicion.Submodulos() {
		if ctx.submodulos[nodo.Clave()].EstadoSubmoduloID == aprobado.ID {
			continue
		}
		if len(s.validador.ValidarSubmodulo(nodo, iniciativa)) > 0 {
			conPendientes = append(conPendientes, "«"+nodo.Nombre+"»")
		}
	}
	switch len(conPendientes) {
	case 0:
		return nil
	case 1:
		return errorConflicto("El submódulo %s tiene pendientes. Ábralo, corrija lo señalado y guárdelo de nuevo.", conPendientes[0])
	default:
		ultimo := len(conPendientes) - 1
		return errorConflicto("Los submódulos %s y %s tienen pendientes. Ábralos, corrija lo señalado y guárdelos de nuevo.",
			strings.Join(conPendientes[:ultimo], ", "), conPendientes[ultimo])
	}
}
