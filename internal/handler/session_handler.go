package handler

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"glassier/internal/domain"
	"glassier/internal/middleware"
	"glassier/internal/repository"
	"glassier/internal/service"
)

// --- Input/Output types for session endpoints ---

type ListSessionsOutput struct {
	Body []domain.Session
}

type RevokeSessionInput struct {
	ID string `path:"id" required:"true" doc:"Session ID"`
}

type RevokeSessionOutput struct {
	Body struct {
		Message string `json:"message" doc:"Status message"`
	}
}

type GetSessionByRequestInput struct {
	ID string `path:"id" required:"true" doc:"Request ID"`
}

type GetSessionsByRequestOutput struct {
	Body []domain.Session
}

// registerSessionRoutes registers all session-related Huma operations.
func registerSessionRoutes(api huma.API, sessionSvc *service.SessionService, sessionRepo repository.SessionRepository) {
	// GET /sessions - List active sessions
	huma.Register(api, huma.Operation{
		OperationID: "list-sessions",
		Method:      http.MethodGet,
		Path:        "/sessions",
		Summary:     "List active sessions",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, input *struct{}) (*ListSessionsOutput, error) {
		sessions, err := sessionRepo.ListActive(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}

		resp := &ListSessionsOutput{}
		resp.Body = sessions
		return resp, nil
	})

	// POST /sessions/{id}/revoke - Revoke a session
	huma.Register(api, huma.Operation{
		OperationID: "revoke-session",
		Method:      http.MethodPost,
		Path:        "/sessions/{id}/revoke",
		Summary:     "Revoke an active session",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, input *RevokeSessionInput) (*RevokeSessionOutput, error) {
		actorEmail := middleware.UserEmailFromContext(ctx)
		if actorEmail == "" {
			return nil, huma.Error401Unauthorized("user information not found in context")
		}

		if err := sessionSvc.RevokeSession(ctx, input.ID, actorEmail); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}

		resp := &RevokeSessionOutput{}
		resp.Body.Message = "session revoked"
		return resp, nil
	})

	// GET /requests/{id}/sessions - Get sessions for a request
	huma.Register(api, huma.Operation{
		OperationID: "get-sessions-by-request",
		Method:      http.MethodGet,
		Path:        "/requests/{id}/sessions",
		Summary:     "Get the sessions associated with a request",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, input *GetSessionByRequestInput) (*GetSessionsByRequestOutput, error) {
		sessions, err := sessionSvc.GetSessionsByRequestID(ctx, input.ID)
		if err != nil {
			return nil, huma.Error404NotFound("no sessions found for this request")
		}

		resp := &GetSessionsByRequestOutput{}
		resp.Body = sessions
		return resp, nil
	})
}
