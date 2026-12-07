package httptransport

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/knowledgebase"
)

func listKnowledgeBases(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.KnowledgeBases == nil {
			c.String(http.StatusNotImplemented, "knowledge base management is unavailable")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		items, err := a.KnowledgeBases.List(c.Request.Context(), authCtx.UserID)
		if err != nil {
			writeKnowledgeBaseError(c, err)
			return
		}
		result := make([]knowledgeBaseResponse, 0, len(items))
		for _, item := range items {
			result = append(result, toKnowledgeBaseResponse(item))
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func createKnowledgeBase(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.KnowledgeBases == nil {
			c.String(http.StatusNotImplemented, "knowledge base management is unavailable")
			return
		}
		var body knowledgeBaseRequest
		if !decodeJSON(c, &body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		item, err := a.KnowledgeBases.Create(c.Request.Context(), authCtx.UserID, body.Name, body.RootPath)
		if err != nil {
			writeKnowledgeBaseError(c, err)
			return
		}
		c.JSON(http.StatusCreated, toKnowledgeBaseResponse(item))
	}
}

func updateKnowledgeBase(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.KnowledgeBases == nil {
			c.String(http.StatusNotImplemented, "knowledge base management is unavailable")
			return
		}
		var body knowledgeBaseRequest
		if !decodeJSON(c, &body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		item, err := a.KnowledgeBases.Update(c.Request.Context(), authCtx.UserID, c.Param("id"), body.Name, body.RootPath)
		if err != nil {
			writeKnowledgeBaseError(c, err)
			return
		}
		c.JSON(http.StatusOK, toKnowledgeBaseResponse(item))
	}
}

func deleteKnowledgeBase(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.KnowledgeBases == nil {
			c.String(http.StatusNotImplemented, "knowledge base management is unavailable")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		if err := a.KnowledgeBases.Delete(c.Request.Context(), authCtx.UserID, c.Param("id")); err != nil {
			writeKnowledgeBaseError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func listKnowledgeBaseTree(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.KnowledgeBases == nil {
			c.String(http.StatusNotImplemented, "knowledge base management is unavailable")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		items, err := a.KnowledgeBases.Tree(c.Request.Context(), authCtx.UserID, c.Param("id"))
		if err != nil {
			writeKnowledgeBaseError(c, err)
			return
		}
		result := make([]knowledgeBaseFileResponse, 0, len(items))
		for _, item := range items {
			result = append(result, knowledgeBaseFileResponse{Path: item.Path, Name: item.Name, IsDir: item.IsDir, Size: item.Size, ModifiedAt: item.ModifiedAt})
		}
		c.JSON(http.StatusOK, gin.H{"items": result})
	}
}

func readKnowledgeBaseFile(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.KnowledgeBases == nil {
			c.String(http.StatusNotImplemented, "knowledge base management is unavailable")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		content, err := a.KnowledgeBases.ReadFile(c.Request.Context(), authCtx.UserID, c.Param("id"), c.Query("path"))
		if err != nil {
			writeKnowledgeBaseError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"path": c.Query("path"), "content": content})
	}
}

func writeKnowledgeBaseFile(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.KnowledgeBases == nil {
			c.String(http.StatusNotImplemented, "knowledge base management is unavailable")
			return
		}
		var body knowledgeBaseFileRequest
		if !decodeJSON(c, &body) {
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		if c.Request.Method == http.MethodPost {
			filename := strings.TrimSpace(body.Path)
			if !validNewKnowledgeBaseFilename(filename) {
				c.String(http.StatusBadRequest, "knowledge base: invalid markdown filename")
				return
			}
			if err := a.KnowledgeBases.CreateFile(c.Request.Context(), authCtx.UserID, c.Param("id"), filename, body.Content); err != nil {
				writeKnowledgeBaseError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
			return
		}
		if err := a.KnowledgeBases.WriteFile(c.Request.Context(), authCtx.UserID, c.Param("id"), body.Path, body.Content); err != nil {
			writeKnowledgeBaseError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func validNewKnowledgeBaseFilename(value string) bool {
	name := strings.TrimSpace(value)
	if name == "" || name == "." || name == ".." || !strings.EqualFold(filepath.Ext(name), ".md") {
		return false
	}
	if strings.ContainsAny(name, `/\\<>:"|?*`) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return false
	}
	for _, char := range name {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}

func deleteKnowledgeBaseFile(a *app.App) gin.HandlerFunc {
	return func(c *gin.Context) {
		if a.KnowledgeBases == nil {
			c.String(http.StatusNotImplemented, "knowledge base management is unavailable")
			return
		}
		authCtx := auth.FromContext(c.Request.Context())
		if err := a.KnowledgeBases.DeleteFile(c.Request.Context(), authCtx.UserID, c.Param("id"), c.Query("path")); err != nil {
			writeKnowledgeBaseError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	}
}

func toKnowledgeBaseResponse(item knowledgebase.KnowledgeBase) knowledgeBaseResponse {
	return knowledgeBaseResponse{ID: item.ID, Name: item.Name, RootPath: item.RootPath, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt}
}

func writeKnowledgeBaseError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, knowledgebase.ErrNotFound):
		c.String(http.StatusNotFound, err.Error())
	case errors.Is(err, knowledgebase.ErrInvalidRequest), errors.Is(err, knowledgebase.ErrInvalidPath), errors.Is(err, knowledgebase.ErrNotDirectory), errors.Is(err, knowledgebase.ErrBinaryFile), errors.Is(err, knowledgebase.ErrFileTooLarge), errors.Is(err, knowledgebase.ErrFileExists):
		c.String(http.StatusBadRequest, err.Error())
	default:
		c.String(http.StatusInternalServerError, strings.TrimSpace(err.Error()))
	}
}
