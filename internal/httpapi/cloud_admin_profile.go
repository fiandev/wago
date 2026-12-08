package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
)

// Cloud API business profile, compliance, WABA reads and user administration
// (T3).
//
// Every operation mirrors src/api/cloud/admin/handlers.rs: the request is
// validated first (caller-supplied IDs go through cloud.ValidateGraphID,
// bodies are checked before any outbound call), then one Graph call is made
// against the session's stored phone number, WABA, business or app ID and
// Meta's JSON is returned unchanged. The business profile photo is the one
// exception: it uses Meta's Resumable Upload API to obtain a file handle and
// then attaches that handle to the profile, exactly like Rust.
//
// Error mapping matches the rest of the cloud surface: a Meta 4xx becomes 400
// with Meta's error body, a Meta 5xx or transport failure becomes 500. The
// access token is never logged and never returned in a response.

// --- request bodies -------------------------------------------------------

// cloudUpdateBusinessProfileBody is POST /cloud/business-profile. Omitted
// fields are left unchanged by Meta. Websites is a pointer so an explicit
// empty array ("clear the websites") stays distinguishable from an omitted
// field, matching Rust's Option<Vec<String>>.
type cloudUpdateBusinessProfileBody struct {
	About                *string   `json:"about,omitempty" nullable:"true"`
	Address              *string   `json:"address,omitempty" nullable:"true"`
	Description          *string   `json:"description,omitempty" nullable:"true"`
	Email                *string   `json:"email,omitempty" nullable:"true"`
	Vertical             *string   `json:"vertical,omitempty" nullable:"true" doc:"Meta's industry enum, e.g. RETAIL, EDU, PROF_SERVICES."`
	Websites             *[]string `json:"websites,omitempty" nullable:"true"`
	ProfilePictureHandle *string   `json:"profile_picture_handle,omitempty" nullable:"true" doc:"Handle from POST /cloud/business-profile/photo."`
	_                    struct{}  `json:"-" additionalProperties:"true"`
}

// cloudBusinessComplianceBody is POST /cloud/business-compliance (India
// business compliance). entity_name, entity_type and is_registered are
// required; the remaining fields are passed through when supplied.
type cloudBusinessComplianceBody struct {
	EntityName              string   `json:"entity_name" required:"true"`
	EntityType              string   `json:"entity_type" required:"true" doc:"e.g. LIMITED_LIABILITY_PARTNERSHIP, PRIVATE_COMPANY, SOLE_PROPRIETORSHIP, OTHER."`
	IsRegistered            bool     `json:"is_registered" required:"true"`
	OtherEntityType         *string  `json:"other_entity_type,omitempty" nullable:"true"`
	GrievanceOfficerDetails anyJSON  `json:"grievance_officer_details,omitempty"`
	CustomerCareDetails     anyJSON  `json:"customer_care_details,omitempty"`
	_                       struct{} `json:"-" additionalProperties:"true"`
}

// cloudAssignUserBody is POST /cloud/assigned-users (Embedded Signup "Add
// System User to WABA").
type cloudAssignUserBody struct {
	UserID string   `json:"user_id" required:"true"`
	Tasks  []string `json:"tasks" required:"true" doc:"e.g. MANAGE, DEVELOP, MANAGE_TEMPLATES."`
	_      struct{} `json:"-" additionalProperties:"true"`
}

// --- huma inputs/outputs --------------------------------------------------

type cloudUpdateBusinessProfileInput struct {
	SessionID string `path:"session_id"`
	Body      cloudUpdateBusinessProfileBody
}

type cloudBusinessComplianceInput struct {
	SessionID string `path:"session_id"`
	Body      cloudBusinessComplianceBody
}

type cloudAssignUserInput struct {
	SessionID string `path:"session_id"`
	Body      cloudAssignUserBody
}

// cloudProfilePhotoInput is POST /cloud/business-profile/photo. Meta receives
// multipart form data (field "file"); Huma parses it and hands the raw form to
// the handler so the content type / filename fallbacks match Rust exactly.
type cloudProfilePhotoInput struct {
	SessionID string `path:"session_id"`
	RawBody   multipart.Form
}

// cloudProfilePhotoResult is the re-shaped response for the photo upload: the
// file handle plus Meta's reply to the profile attach call.
type cloudProfilePhotoResult struct {
	Handle       string          `json:"handle"`
	MetaResponse json.RawMessage `json:"meta_response"`
}

type cloudProfilePhotoOutput struct {
	Body cloudProfilePhotoResult
}

// Graph field selections, copied verbatim from the Rust handlers so Meta
// receives exactly the same query parameters.
const (
	cloudBusinessProfileFields   = "about,address,description,email,profile_picture_url,websites,vertical"
	cloudBusinessPortfolioFields = "id,name,timezone_id"
)

const cloudProfileBasePath = "/api/v1/sessions/{session_id}/cloud"

// cloudProfileCall resolves the session's Cloud client and runs one Graph
// call, mapping Meta's rejections the same way the other cloud groups do.
func cloudProfileCall(ctx context.Context, a *app.App, sessionID string, call func(*cloud.SessionClient) (json.RawMessage, error)) (*cloudRawOutput, error) {
	sc, err := cloudAnalyticsSession(ctx, a, sessionID)
	if err != nil {
		return nil, err
	}
	raw, err := call(sc)
	if err != nil {
		return nil, cloudProfileGraphError(err)
	}
	return &cloudRawOutput{Body: raw}, nil
}

// cloudProfileGraphError maps a Graph client error while leaving a
// handler-supplied validation error (which already carries its status)
// untouched.
func cloudProfileGraphError(err error) error {
	var existing *APIError
	if errors.As(err, &existing) {
		return existing
	}
	return cloudAnalyticsGraphError(err)
}

// cloudProfileApp returns the session's stored app ID after validating it as a
// Graph ID. The resumable-upload session is opened on the app, so a session
// connected without an app ID gets the Rust "stored" error instead of an
// outbound call.
func cloudProfileApp(ctx context.Context, a *app.App, sessionID string) (string, error) {
	creds, err := a.DB.GetCloudCredentials(ctx, sessionID)
	if err != nil {
		return "", MapError(a.Logger, err)
	}
	if creds.AppID == nil || cloud.ValidateGraphID(*creds.AppID) != nil {
		return "", apiErr(http.StatusBadRequest, "session has no app_id; set it via POST /cloud/connect")
	}
	return *creds.AppID, nil
}

// cloudProfileOptionalJSON treats an absent or explicit JSON null as "not
// supplied", matching serde's Option<Value>.
func cloudProfileOptionalJSON(raw anyJSON) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return json.RawMessage(trimmed)
}

// cloudProfileBody builds Meta's business-profile update payload. It mirrors
// Rust's profile_body: at least one field is required and at most two
// websites are allowed.
func cloudProfileBody(r cloudUpdateBusinessProfileBody) (map[string]any, error) {
	body := map[string]any{"messaging_product": "whatsapp"}
	any := false
	fields := []struct {
		key   string
		value *string
	}{
		{"about", r.About},
		{"address", r.Address},
		{"description", r.Description},
		{"email", r.Email},
		{"vertical", r.Vertical},
		{"profile_picture_handle", r.ProfilePictureHandle},
	}
	for _, field := range fields {
		if field.value != nil {
			body[field.key] = *field.value
			any = true
		}
	}
	if r.Websites != nil {
		if len(*r.Websites) > 2 {
			return nil, apiErr(http.StatusBadRequest, "at most 2 websites are allowed")
		}
		body["websites"] = *r.Websites
		any = true
	}
	if !any {
		return nil, apiErr(http.StatusBadRequest, "at least one profile field is required")
	}
	return body, nil
}

// cloudProfileAbsoluteURL resolves a path (or Meta-returned upload ID) against
// the session client's Graph root. AbsoluteURL requests bypass the client's own
// path prefixing, so the version segment is added here.
func cloudProfileAbsoluteURL(client *cloud.Client, path string) string {
	return strings.TrimRight(client.BaseURL(), "/") + "/" + strings.Trim(client.Version(), "/") + "/" + path
}

// cloudProfileUploadSessionID validates a Meta-returned upload session ID
// ("upload:MTph...?sig=...") before it is placed in a URL path. This mirrors
// Rust's graph_id_with_colon: the caller cannot supply it, but Meta's response
// is still checked.
func cloudProfileUploadSessionID(raw string) (string, bool) {
	if raw == "" || len(raw) > 1024 {
		return "", false
	}
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' {
			continue
		}
		switch b {
		case '_', '-', '.', ':', '?', '=', '&', '%':
			continue
		}
		return "", false
	}
	return raw, true
}

// readLimitedFile reads one multipart part, refusing anything larger than the
// configured media upload cap.
func readLimitedFile(file io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, apiErr(http.StatusBadRequest, err.Error())
	}
	if int64(len(data)) > limit {
		return nil, apiErr(http.StatusRequestEntityTooLarge, "Uploaded file is too large")
	}
	return data, nil
}

// cloudProfileResumableUpload runs Meta's Resumable Upload API: open an upload
// session on the app, push the bytes as one chunk, and return the file handle
// Meta expects as profile_picture_handle. This API authenticates with
// "OAuth <token>", not "Bearer <token>".
func cloudProfileResumableUpload(ctx context.Context, client *cloud.Client, sc *cloud.SessionClient, appID string, data []byte, mimeType, fileName string) (string, error) {
	token := sc.Credentials().AccessToken
	auth := map[string]string{"Authorization": "OAuth " + token}

	sessionRaw, err := sc.Do(ctx, cloud.Request{
		Method:      http.MethodPost,
		AbsoluteURL: cloudProfileAbsoluteURL(client, appID+"/uploads"),
		Query: url.Values{
			"file_length": []string{strconv.Itoa(len(data))},
			"file_type":   []string{mimeType},
			"file_name":   []string{fileName},
		},
		Headers: auth,
	})
	if err != nil {
		return "", err
	}
	var session struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(sessionRaw, &session); err != nil {
		return "", apiErr(http.StatusInternalServerError,
			fmt.Sprintf("Meta call failed: upload session response had no usable id: %s", sessionRaw))
	}
	uploadID, ok := cloudProfileUploadSessionID(session.ID)
	if !ok {
		return "", apiErr(http.StatusInternalServerError,
			fmt.Sprintf("Meta call failed: upload session response had no usable id: %s", sessionRaw))
	}

	uploadedRaw, err := sc.RawUpload(ctx,
		cloudProfileAbsoluteURL(client, uploadID),
		map[string]string{
			"Authorization": "OAuth " + token,
			"file_offset":   "0",
		},
		data, "")
	if err != nil {
		return "", err
	}
	var uploaded struct {
		Handle string `json:"h"`
	}
	if err := json.Unmarshal(uploadedRaw, &uploaded); err != nil || uploaded.Handle == "" {
		return "", apiErr(http.StatusInternalServerError,
			fmt.Sprintf("Meta call failed: upload response had no file handle: %s", uploadedRaw))
	}
	return uploaded.Handle, nil
}

// --- routes ---------------------------------------------------------------

func registerCloudAdminProfileRoutes(api huma.API, a *app.App) {
	// 1. GET /cloud/business-profile
	huma.Register(api, cloudOperation("get_business_profile", http.MethodGet, cloudProfileBasePath+"/business-profile"),
		func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				phone, err := cloudAnalyticsPhone(sc)
				if err != nil {
					return nil, err
				}
				return sc.Get(ctx, phone+"/whatsapp_business_profile", cloudFieldsQuery(cloudBusinessProfileFields))
			})
		})

	// 2. POST /cloud/business-profile
	//
	// update_business_profile is a frozen operation ID that also names the
	// session PATCH /business/profile operation, so it is registered through
	// registerFrozen to avoid Huma's duplicate-ID panic.
	registerFrozen(api, cloudOperation("update_business_profile", http.MethodPost, cloudProfileBasePath+"/business-profile"),
		func(ctx context.Context, in *cloudUpdateBusinessProfileInput) (*cloudRawOutput, error) {
			body, err := cloudProfileBody(in.Body)
			if err != nil {
				return nil, err
			}
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				phone, err := cloudAnalyticsPhone(sc)
				if err != nil {
					return nil, err
				}
				return sc.Post(ctx, phone+"/whatsapp_business_profile", nil, body)
			})
		})

	// 3. POST /cloud/business-profile/photo
	maxUploadBytes := int64(100 << 20)
	if a.Config != nil && a.Config.MaxMediaUploadBytes > 0 {
		maxUploadBytes = a.Config.MaxMediaUploadBytes
	}
	photoOp := cloudOperation("upload_business_profile_photo", http.MethodPost, cloudProfileBasePath+"/business-profile/photo")
	photoOp.MaxBodyBytes = maxUploadBytes
	huma.Register(api, photoOp, func(ctx context.Context, in *cloudProfilePhotoInput) (*cloudProfilePhotoOutput, error) {
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		appID, err := cloudProfileApp(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		phone, err := cloudAnalyticsPhone(sc)
		if err != nil {
			return nil, err
		}

		var header *multipart.FileHeader
		if files := in.RawBody.File["file"]; len(files) > 0 {
			// Rust keeps the last part named "file" when the field repeats.
			header = files[len(files)-1]
		}
		if header == nil {
			return nil, apiErr(http.StatusBadRequest, "No file provided")
		}
		mimeType := strings.TrimSpace(header.Header.Get("Content-Type"))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		fileName := header.Filename
		if fileName == "" {
			fileName = "profile.jpg"
		}
		if err := cloudAnalyticsOneOf(mimeType, []string{"image/jpeg", "image/png"}, "file content type"); err != nil {
			return nil, err
		}

		file, err := header.Open()
		if err != nil {
			return nil, apiErr(http.StatusBadRequest, err.Error())
		}
		defer func() { _ = file.Close() }()
		data, err := readLimitedFile(file, maxUploadBytes)
		if err != nil {
			return nil, err
		}

		handle, err := cloudProfileResumableUpload(ctx, a.Cloud.Client(), sc, appID, data, mimeType, fileName)
		if err != nil {
			return nil, cloudProfileGraphError(err)
		}

		raw, err := sc.Post(ctx, phone+"/whatsapp_business_profile", nil, map[string]any{
			"messaging_product":      "whatsapp",
			"profile_picture_handle": handle,
		})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudProfilePhotoOutput{Body: cloudProfilePhotoResult{
			Handle:       handle,
			MetaResponse: raw,
		}}, nil
	})

	// 4. GET /cloud/business-compliance
	huma.Register(api, cloudOperation("get_business_compliance", http.MethodGet, cloudProfileBasePath+"/business-compliance"),
		func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				phone, err := cloudAnalyticsPhone(sc)
				if err != nil {
					return nil, err
				}
				return sc.Get(ctx, phone+"/business_compliance_info", nil)
			})
		})

	// 5. POST /cloud/business-compliance
	huma.Register(api, cloudOperation("set_business_compliance", http.MethodPost, cloudProfileBasePath+"/business-compliance"),
		func(ctx context.Context, in *cloudBusinessComplianceInput) (*cloudRawOutput, error) {
			body := map[string]any{
				"messaging_product": "whatsapp",
				"entity_name":       in.Body.EntityName,
				"entity_type":       in.Body.EntityType,
				"is_registered":     in.Body.IsRegistered,
			}
			if in.Body.OtherEntityType != nil {
				body["other_entity_type"] = *in.Body.OtherEntityType
			}
			if details := cloudProfileOptionalJSON(in.Body.GrievanceOfficerDetails); details != nil {
				body["grievance_officer_details"] = details
			}
			if details := cloudProfileOptionalJSON(in.Body.CustomerCareDetails); details != nil {
				body["customer_care_details"] = details
			}
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				phone, err := cloudAnalyticsPhone(sc)
				if err != nil {
					return nil, err
				}
				return sc.Post(ctx, phone+"/business_compliance_info", nil, body)
			})
		})

	// 6. GET /cloud/business-portfolio
	huma.Register(api, cloudOperation("business_portfolio", http.MethodGet, cloudProfileBasePath+"/business-portfolio"),
		func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				business, err := cloudAnalyticsBusiness(ctx, a, in.SessionID)
				if err != nil {
					return nil, err
				}
				return sc.Get(ctx, business, cloudFieldsQuery(cloudBusinessPortfolioFields))
			})
		})

	// 7. GET /cloud/waba
	huma.Register(api, cloudOperation("get_waba", http.MethodGet, cloudProfileBasePath+"/waba"),
		func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				waba, err := cloudAnalyticsWABA(sc)
				if err != nil {
					return nil, err
				}
				return sc.Get(ctx, waba, nil)
			})
		})

	// 8. GET /cloud/owned-wabas
	huma.Register(api, cloudOperation("owned_wabas", http.MethodGet, cloudProfileBasePath+"/owned-wabas"),
		func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				business, err := cloudAnalyticsBusiness(ctx, a, in.SessionID)
				if err != nil {
					return nil, err
				}
				return sc.Get(ctx, business+"/owned_whatsapp_business_accounts", nil)
			})
		})

	// 9. GET /cloud/client-wabas
	huma.Register(api, cloudOperation("client_wabas", http.MethodGet, cloudProfileBasePath+"/client-wabas"),
		func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				business, err := cloudAnalyticsBusiness(ctx, a, in.SessionID)
				if err != nil {
					return nil, err
				}
				return sc.Get(ctx, business+"/client_whatsapp_business_accounts", nil)
			})
		})

	// 10. GET /cloud/debug-token
	huma.Register(api, cloudOperation("debug_token", http.MethodGet, cloudProfileBasePath+"/debug-token"),
		func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				// Meta's debug_token takes the token being inspected as a
				// query parameter; it is never echoed in a log or response.
				return sc.Get(ctx, "debug_token", url.Values{
					"input_token": []string{sc.Credentials().AccessToken},
				})
			})
		})

	// 11. GET /cloud/assigned-users
	huma.Register(api, cloudOperation("list_assigned_users", http.MethodGet, cloudProfileBasePath+"/assigned-users"),
		func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				waba, err := cloudAnalyticsWABA(sc)
				if err != nil {
					return nil, err
				}
				business, err := cloudAnalyticsBusiness(ctx, a, in.SessionID)
				if err != nil {
					return nil, err
				}
				return sc.Get(ctx, waba+"/assigned_users", url.Values{"business": []string{business}})
			})
		})

	// 12. POST /cloud/assigned-users
	huma.Register(api, cloudOperation("assign_user", http.MethodPost, cloudProfileBasePath+"/assigned-users"),
		func(ctx context.Context, in *cloudAssignUserInput) (*cloudRawOutput, error) {
			// Validation runs before the session lookup, exactly like Rust's
			// `path_id(...)?` ahead of `ctx(...)`.
			user, err := cloudAnalyticsPathID(in.Body.UserID, "user_id")
			if err != nil {
				return nil, err
			}
			if len(in.Body.Tasks) == 0 {
				return nil, apiErr(http.StatusBadRequest, "tasks must not be empty")
			}
			tasks, err := cloudAnalyticsFieldList(strings.Join(in.Body.Tasks, ","), "tasks")
			if err != nil {
				return nil, err
			}
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				waba, err := cloudAnalyticsWABA(sc)
				if err != nil {
					return nil, err
				}
				return sc.Post(ctx, waba+"/assigned_users", url.Values{
					"user":  []string{user},
					"tasks": []string{tasks},
				}, nil)
			})
		})

	// 13. GET /cloud/system-users
	huma.Register(api, cloudOperation("list_system_users", http.MethodGet, cloudProfileBasePath+"/system-users"),
		func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
			return cloudProfileCall(ctx, a, in.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				business, err := cloudAnalyticsBusiness(ctx, a, in.SessionID)
				if err != nil {
					return nil, err
				}
				return sc.Get(ctx, business+"/system_users", nil)
			})
		})
}
