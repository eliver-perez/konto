package httpapi

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"

	"github.com/eliver-perez/konto/internal/platform"
	"github.com/eliver-perez/konto/internal/profiles"
)

// Manejadores del panel para los perfiles de lectura y su probador (secciones 10.3, 10.8 y 16).

// maxProfileBodyBytes es el tamaño máximo de una petición con reglas: las reglas pueden llegar a
// 64 KB y el JSON que las envuelve agrega escapes y los demás datos.
const maxProfileBodyBytes = 256 * 1024

// handleListProfiles devuelve todos los perfiles de lectura.
func (server *Server) handleListProfiles(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	items, err := server.profiles.List(r.Context(), actor)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleCreateProfile da de alta un perfil con su borrador.
func (server *Server) handleCreateProfile(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Name   string          `json:"name"`
		BankID string          `json:"bank_id"`
		Kind   string          `json:"kind"`
		Notes  string          `json:"notes"`
		Rules  json.RawMessage `json:"rules"`
	}
	if !decodeJSONLimit(w, r, &input, maxProfileBodyBytes) {
		return
	}
	detail, err := server.profiles.Create(r.Context(), actor, profiles.ProfileInput{
		Name:   input.Name,
		BankID: input.BankID,
		Kind:   input.Kind,
		Notes:  input.Notes,
		Rules:  input.Rules,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

// handleGetProfile devuelve un perfil con su borrador, sus reglas publicadas y sus versiones.
func (server *Server) handleGetProfile(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	detail, err := server.profiles.Get(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleUpdateProfile cambia los datos de un perfil. Solo cambia lo que viene en la petición.
func (server *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Name   *string `json:"name"`
		BankID *string `json:"bank_id"`
		Kind   *string `json:"kind"`
		Notes  *string `json:"notes"`
		Active *bool   `json:"active"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	detail, err := server.profiles.Update(r.Context(), actor, r.PathValue("id"), profiles.ProfileUpdate{
		Name:   input.Name,
		BankID: input.BankID,
		Kind:   input.Kind,
		Notes:  input.Notes,
		Active: input.Active,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleSaveProfileDraft guarda el borrador de reglas de un perfil.
func (server *Server) handleSaveProfileDraft(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Rules json.RawMessage `json:"rules"`
	}
	if !decodeJSONLimit(w, r, &input, maxProfileBodyBytes) {
		return
	}
	detail, err := server.profiles.SaveDraft(r.Context(), actor, r.PathValue("id"), input.Rules)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleDiscardProfileDraft borra el borrador de un perfil.
func (server *Server) handleDiscardProfileDraft(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	detail, err := server.profiles.DiscardDraft(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handlePublishProfile publica el borrador como la versión siguiente.
func (server *Server) handlePublishProfile(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Notes string `json:"notes"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	detail, err := server.profiles.Publish(r.Context(), actor, r.PathValue("id"), input.Notes)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleGetProfileVersion devuelve una versión publicada con sus reglas.
func (server *Server) handleGetProfileVersion(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	version, err := server.profiles.GetVersion(r.Context(), actor, r.PathValue("id"), r.PathValue("version"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, version)
}

// handleExportProfile devuelve el archivo JSON de un perfil: con ?source=draft, su borrador; si
// no, la versión publicada.
func (server *Server) handleExportProfile(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	exported, err := server.profiles.Export(r.Context(), actor, r.PathValue("id"), r.URL.Query().Get("source"))
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, exported)
}

// handleImportProfile recibe el archivo JSON de un perfil: crea el perfil o reemplaza el borrador
// del que tiene el mismo banco y nombre. Responde 201 si lo creó.
func (server *Server) handleImportProfile(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var file profiles.Export
	if !decodeJSONLimit(w, r, &file, maxProfileBodyBytes) {
		return
	}
	detail, created, err := server.profiles.Import(r.Context(), actor, file)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"profile": detail, "created": created})
}

// handleExtractTestText recibe un PDF de prueba (multipart, campo file) y devuelve su texto
// numerado. El PDF se lee en memoria y no se guarda.
func (server *Server) handleExtractTestText(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		writeError(w, http.StatusUnsupportedMediaType, codeUnsupportedMedia, "El archivo debe enviarse como multipart/form-data.")
		return
	}
	upload, err := readUpload(w, r)
	switch {
	case errors.Is(err, errUploadTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, codeBodyTooLarge, "El archivo pasa del tamaño máximo (15 MB).")
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, codeInvalidJSON, "El formulario no tiene el formato esperado.")
		return
	case upload.Data == nil:
		writeFieldErrors(w, map[string]string{"file": "Elige el PDF de prueba."})
		return
	}
	text, err := server.profiles.ExtractText(r.Context(), actor, upload.FileName, upload.Data)
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, text)
}

// handleTestRules lee el texto de prueba con unas reglas y devuelve el resultado en vivo.
func (server *Server) handleTestRules(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	var input struct {
		Token       string          `json:"token"`
		Rules       json.RawMessage `json:"rules"`
		Generic     bool            `json:"generic"`
		AccountKind string          `json:"account_kind"`
	}
	if !decodeJSONLimit(w, r, &input, maxProfileBodyBytes) {
		return
	}
	result, err := server.profiles.TestRules(r.Context(), actor, profiles.TestInput{
		Token:       input.Token,
		Rules:       input.Rules,
		Generic:     input.Generic,
		AccountKind: input.AccountKind,
	})
	if err != nil {
		server.writeServiceError(w, r, err, passwordField{})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handleForgetTestText borra de la memoria el texto de un PDF de prueba.
func (server *Server) handleForgetTestText(w http.ResponseWriter, r *http.Request, actor platform.Actor) {
	server.profiles.ForgetText(actor, r.PathValue("token"))
	writeNoContent(w)
}
