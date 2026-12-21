package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"glassier/internal/domain"
	"glassier/internal/middleware"
	"glassier/internal/service"
)

// --- Input/Output types for request endpoints ---

type CreateRequestInput struct {
	Body struct {
		PolicyName        string   `json:"policy_name" required:"true" doc:"Name of the break glass policy"`
		PermissionSetName string   `json:"permission_set_name" required:"true" doc:"Name of the permission set to assign"`
		AccountIDs        []string `json:"account_ids" required:"true" minItems:"1" doc:"AWS account IDs to request access for"`
		Duration          string   `json:"duration,omitempty" doc:"Requested duration (e.g. 1h, 30m). Uses policy default if empty."`
		Reason            string   `json:"reason" required:"true" minLength:"10" doc:"Reason for the break glass request"`
	}
}

type CreateRequestOutput struct {
	Body domain.Request
}

type ListRequestsInput struct {
	Page    int    `query:"page" default:"1" minimum:"1" doc:"Page number, starting at 1"`
	PerPage int    `query:"per_page" default:"50" minimum:"1" maximum:"200" doc:"Requests per page"`
	Status  string `query:"status" enum:"pending,active,expired,denied,revoked" doc:"Only requests with this status"`
	Query   string `query:"q" doc:"Case-insensitive search over ID, policy, requester and reason"`
}

type ListRequestsOutput struct {
	TotalCount int `header:"X-Total-Count" doc:"Number of requests matching the filter across all pages"`
	Body       []domain.Request
}

type GetRequestInput struct {
	ID string `path:"id" required:"true" doc:"Request ID"`
}

type GetRequestOutput struct {
	Body domain.Request
}

type ApproveRequestInput struct {
	ID string `path:"id" required:"true" doc:"Request ID"`
}

type ApproveRequestOutput struct {
	Body struct {
		Message string `json:"message" doc:"Status message"`
	}
}

type DenyRequestInput struct {
	ID   string `path:"id" required:"true" doc:"Request ID"`
	Body struct {
		Reason string `json:"reason" required:"true" minLength:"1" doc:"Reason for denying the request"`
	}
}

type DenyRequestOutput struct {
	Body struct {
		Message string `json:"message" doc:"Status message"`
	}
}

// registerRequestRoutes registers all request-related Huma operations.
func registerRequestRoutes(api huma.API, requestSvc *service.RequestService) {
	// POST /requests - Create a new break glass request
	huma.Register(api, huma.Operation{
		OperationID:   "create-request",
		Method:        http.MethodPost,
		Path:          "/requests",
		Summary:       "Create a break glass request",
		Tags:          []string{"Requests"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, input *CreateRequestInput) (*CreateRequestOutput, error) {
		requesterEmail := middleware.UserEmailFromContext(ctx)
		requesterName := middleware.UserNameFromContext(ctx)
		if requesterEmail == "" || requesterName == "" {
			return nil, huma.Error401Unauthorized("user information not found in context")
		}

		var duration time.Duration
		if input.Body.Duration != "" {
			var err error
			duration, err = time.ParseDuration(input.Body.Duration)
			if err != nil {
				return nil, huma.Error400BadRequest("invalid duration format: " + err.Error())
			}
		}

		req, err := requestSvc.CreateRequest(
			ctx,
			input.Body.PolicyName,
			input.Body.PermissionSetName,
			input.Body.AccountIDs,
			requesterName,
			requesterEmail,
			duration,
			input.Body.Reason,
		)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}

		resp := &CreateRequestOutput{}
		resp.Body = *req
		return resp, nil
	})

	// GET /requests - List requests, one page at a time
	huma.Register(api, huma.Operation{
		OperationID: "list-requests",
		Method:      http.MethodGet,
		Path:        "/requests",
		Summary:     "List break glass requests, newest first, one page at a time",
		Tags:        []string{"Requests"},
	}, func(ctx context.Context, input *ListRequestsInput) (*ListRequestsOutput, error) {
		page, err := requestSvc.ListRequestsPage(ctx, input.Status, input.Query, input.Page, input.PerPage)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}

		resp := &ListRequestsOutput{TotalCount: page.Total}
		resp.Body = page.Requests
		return resp, nil
	})

	// GET /requests/{id} - Get request details
	huma.Register(api, huma.Operation{
		OperationID: "get-request",
		Method:      http.MethodGet,
		Path:        "/requests/{id}",
		Summary:     "Get a break glass request by ID",
		Tags:        []string{"Requests"},
	}, func(ctx context.Context, input *GetRequestInput) (*GetRequestOutput, error) {
		req, err := requestSvc.GetRequest(ctx, input.ID)
		if err != nil {
			return nil, huma.Error404NotFound("request not found")
		}

		resp := &GetRequestOutput{}
		resp.Body = *req
		return resp, nil
	})

	// POST /requests/{id}/approve - Approve a request
	huma.Register(api, huma.Operation{
		OperationID: "approve-request",
		Method:      http.MethodPost,
		Path:        "/requests/{id}/approve",
		Summary:     "Approve a break glass request",
		Tags:        []string{"Requests"},
	}, func(ctx context.Context, input *ApproveRequestInput) (*ApproveRequestOutput, error) {
		approverEmail := middleware.UserEmailFromContext(ctx)
		if approverEmail == "" {
			return nil, huma.Error401Unauthorized("user information not found in context")
		}

		if err := requestSvc.ApproveRequest(ctx, input.ID, approverEmail); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}

		resp := &ApproveRequestOutput{}
		resp.Body.Message = "request approved and activated"
		return resp, nil
	})

	// POST /requests/{id}/deny - Deny a request
	huma.Register(api, huma.Operation{
		OperationID: "deny-request",
		Method:      http.MethodPost,
		Path:        "/requests/{id}/deny",
		Summary:     "Deny a break glass request",
		Tags:        []string{"Requests"},
	}, func(ctx context.Context, input *DenyRequestInput) (*DenyRequestOutput, error) {
		approverEmail := middleware.UserEmailFromContext(ctx)
		if approverEmail == "" {
			return nil, huma.Error401Unauthorized("user information not found in context")
		}

		if err := requestSvc.DenyRequest(ctx, input.ID, approverEmail, input.Body.Reason); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}

		resp := &DenyRequestOutput{}
		resp.Body.Message = "request denied"
		return resp, nil
	})

}
