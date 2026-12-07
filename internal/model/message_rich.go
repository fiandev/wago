package model

// ButtonItem represents a single reply button in SendButtonsParams.
type ButtonItem struct {
	ButtonID    string `json:"button_id" required:"true"`
	DisplayText string `json:"display_text" required:"true"`
}

// SendButtonsParams matches the OpenAPI SendButtonsRequest schema.
type SendButtonsParams struct {
	To          string       `json:"to" required:"true"`
	ContentText string       `json:"content_text" required:"true"`
	Buttons     []ButtonItem `json:"buttons" required:"true"`
	HeaderText  *string      `json:"header_text,omitempty"`
	Footer      *string      `json:"footer,omitempty"`
	ReplyTo     *string      `json:"reply_to,omitempty"`
	SendAt      *string      `json:"send_at,omitempty"`
}

// ListRow represents a single row in a ListSection.
type ListRow struct {
	RowID       string  `json:"row_id" required:"true"`
	Title       string  `json:"title" required:"true"`
	Description *string `json:"description,omitempty"`
}

// ListSection represents a section of rows in SendListParams.
type ListSection struct {
	Title string    `json:"title" required:"true"`
	Rows  []ListRow `json:"rows" required:"true"`
}

// SendListParams matches the OpenAPI SendListRequest schema.
type SendListParams struct {
	To          string        `json:"to" required:"true"`
	Title       string        `json:"title" required:"true"`
	Description string        `json:"description" required:"true"`
	ButtonText  string        `json:"button_text" required:"true"`
	Sections    []ListSection `json:"sections" required:"true"`
	Footer      *string       `json:"footer,omitempty"`
	ReplyTo     *string       `json:"reply_to,omitempty"`
	SendAt      *string       `json:"send_at,omitempty"`
}

// NativeFlowButtonItem represents a button in SendInteractiveParams.
type NativeFlowButtonItem struct {
	Name             string `json:"name" required:"true"`
	ButtonParamsJSON string `json:"button_params_json" required:"true"`
}

// SendInteractiveParams matches the OpenAPI SendInteractiveRequest schema.
type SendInteractiveParams struct {
	To         string                 `json:"to" required:"true"`
	BodyText   string                 `json:"body_text" required:"true"`
	Buttons    []NativeFlowButtonItem `json:"buttons" required:"true"`
	FooterText *string                `json:"footer_text,omitempty"`
	ReplyTo    *string                `json:"reply_to,omitempty"`
	FakeReply  *FakeReplyConfig       `json:"fake_reply,omitempty"`
	ViewOnce   bool                   `json:"view_once,omitempty"`
	SendAt     *string                `json:"send_at,omitempty"`
}

// SendCTAURLParams matches the OpenAPI SendCtaUrlRequest schema.
type SendCTAURLParams struct {
	To          string     `json:"to" required:"true"`
	DisplayText string     `json:"display_text" required:"true"`
	URL         string     `json:"url" required:"true"`
	BodyText    string     `json:"body_text,omitempty"`
	HeaderText  *string    `json:"header_text,omitempty"`
	FooterText  *string    `json:"footer_text,omitempty"`
	MerchantURL *string    `json:"merchant_url,omitempty"`
	Image       *MediaData `json:"image,omitempty"`
	ReplyTo     *string    `json:"reply_to,omitempty"`
	SendAt      *string    `json:"send_at,omitempty"`
}

// QuickReplyButtonItem represents a quick-reply button in SendQuickReplyParams.
type QuickReplyButtonItem struct {
	ID          string `json:"id" required:"true"`
	DisplayText string `json:"display_text" required:"true"`
}

// SendQuickReplyParams matches the OpenAPI SendQuickReplyRequest schema.
type SendQuickReplyParams struct {
	To         string                 `json:"to" required:"true"`
	BodyText   string                 `json:"body_text" required:"true"`
	Buttons    []QuickReplyButtonItem `json:"buttons" required:"true"`
	FooterText *string                `json:"footer_text,omitempty"`
	ReplyTo    *string                `json:"reply_to,omitempty"`
	SendAt     *string                `json:"send_at,omitempty"`
}

// SendButtonsResponseParams matches the OpenAPI SendButtonsResponseRequest schema.
type SendButtonsResponseParams struct {
	To                  string  `json:"to" required:"true"`
	SelectedButtonID    string  `json:"selected_button_id" required:"true"`
	SelectedDisplayText string  `json:"selected_display_text" required:"true"`
	ReplyTo             *string `json:"reply_to,omitempty"`
	SendAt              *string `json:"send_at,omitempty"`
}

// SendListResponseParams matches the OpenAPI SendListResponseRequest schema.
type SendListResponseParams struct {
	To            string  `json:"to" required:"true"`
	Title         string  `json:"title" required:"true"`
	SelectedRowID string  `json:"selected_row_id" required:"true"`
	Description   *string `json:"description,omitempty"`
	ReplyTo       *string `json:"reply_to,omitempty"`
	SendAt        *string `json:"send_at,omitempty"`
}

// SendInteractiveResponseParams matches the OpenAPI SendInteractiveResponseRequest schema.
type SendInteractiveResponseParams struct {
	To         string  `json:"to" required:"true"`
	Name       string  `json:"name" required:"true"`
	ParamsJSON string  `json:"params_json" required:"true"`
	BodyText   *string `json:"body_text,omitempty"`
	Version    int32   `json:"version,omitempty"`
	ReplyTo    *string `json:"reply_to,omitempty"`
	SendAt     *string `json:"send_at,omitempty"`
}

// SendTemplateButtonReplyParams matches the OpenAPI SendTemplateButtonReplyRequest schema.
type SendTemplateButtonReplyParams struct {
	To                  string  `json:"to" required:"true"`
	SelectedID          string  `json:"selected_id" required:"true"`
	SelectedDisplayText string  `json:"selected_display_text" required:"true"`
	SelectedIndex       *uint32 `json:"selected_index,omitempty"`
	ReplyTo             *string `json:"reply_to,omitempty"`
	SendAt              *string `json:"send_at,omitempty"`
}

// SendCommentParams matches the OpenAPI SendCommentRequest schema.
type SendCommentParams struct {
	To                string  `json:"to" required:"true"`
	Text              string  `json:"text" required:"true"`
	TargetMessageID   string  `json:"target_message_id" required:"true"`
	TargetChatJID     *string `json:"target_chat_jid,omitempty"`
	TargetParticipant *string `json:"target_participant,omitempty"`
	SendAt            *string `json:"send_at,omitempty"`
}

// SendPollUpdateParams matches the OpenAPI SendPollUpdateRequest schema.
type SendPollUpdateParams struct {
	To              string   `json:"to" required:"true"`
	PollMessageID   string   `json:"poll_message_id" required:"true"`
	SelectedOptions []string `json:"selected_options" required:"true"`
	EncPayload      *string  `json:"enc_payload,omitempty"`
	EncIV           *string  `json:"enc_iv,omitempty"`
	SendAt          *string  `json:"send_at,omitempty"`
}

// SendHighlyStructuredParams matches the OpenAPI SendHighlyStructuredRequest schema.
type SendHighlyStructuredParams struct {
	To          string   `json:"to" required:"true"`
	Namespace   string   `json:"namespace" required:"true"`
	ElementName string   `json:"element_name" required:"true"`
	Params      []string `json:"params,omitempty"`
	FallbackLG  *string  `json:"fallback_lg,omitempty"`
	FallbackLC  *string  `json:"fallback_lc,omitempty"`
	ReplyTo     *string  `json:"reply_to,omitempty"`
	SendAt      *string  `json:"send_at,omitempty"`
}

// SendOrderParams matches the OpenAPI SendOrderRequest schema.
type SendOrderParams struct {
	To                string  `json:"to" required:"true"`
	OrderID           string  `json:"order_id" required:"true"`
	ItemCount         *int32  `json:"item_count,omitempty"`
	Status            *string `json:"status,omitempty"`
	Message           *string `json:"message,omitempty"`
	OrderTitle        *string `json:"order_title,omitempty"`
	SellerJID         *string `json:"seller_jid,omitempty"`
	Token             *string `json:"token,omitempty"`
	TotalAmount1000   *int64  `json:"total_amount_1000,omitempty"`
	TotalCurrencyCode *string `json:"total_currency_code,omitempty"`
	ReplyTo           *string `json:"reply_to,omitempty"`
	SendAt            *string `json:"send_at,omitempty"`
}

// SendInvoiceParams matches the OpenAPI SendInvoiceRequest schema.
type SendInvoiceParams struct {
	To                 string  `json:"to" required:"true"`
	Note               *string `json:"note,omitempty"`
	Token              *string `json:"token,omitempty"`
	AttachmentType     *string `json:"attachment_type,omitempty"`
	AttachmentMimetype *string `json:"attachment_mimetype,omitempty"`
	ReplyTo            *string `json:"reply_to,omitempty"`
	SendAt             *string `json:"send_at,omitempty"`
}

// SendPaymentInviteParams matches the OpenAPI SendPaymentInviteRequest schema.
type SendPaymentInviteParams struct {
	To          string  `json:"to" required:"true"`
	ServiceType *int32  `json:"service_type,omitempty"`
	ReplyTo     *string `json:"reply_to,omitempty"`
	SendAt      *string `json:"send_at,omitempty"`
}

// RequestPaymentParams matches the OpenAPI RequestPaymentRequest schema.
type RequestPaymentParams struct {
	To              string  `json:"to" required:"true"`
	CurrencyCode    string  `json:"currency_code" required:"true"`
	Amount1000      uint64  `json:"amount1000" required:"true"`
	Note            *string `json:"note,omitempty"`
	ExpiryTimestamp *int64  `json:"expiry_timestamp,omitempty"`
	SendAt          *string `json:"send_at,omitempty"`
}

// SendPaymentParams matches the OpenAPI SendPaymentRequest schema.
type SendPaymentParams struct {
	To               string  `json:"to" required:"true"`
	Note             *string `json:"note,omitempty"`
	RequestMessageID *string `json:"request_message_id,omitempty"`
	TransactionData  *string `json:"transaction_data,omitempty"`
	SendAt           *string `json:"send_at,omitempty"`
}

// CancelPaymentRequestParams matches the OpenAPI CancelPaymentRequestRequest schema.
type CancelPaymentRequestParams struct {
	To               string  `json:"to" required:"true"`
	RequestMessageID string  `json:"request_message_id" required:"true"`
	SendAt           *string `json:"send_at,omitempty"`
}

// DeclinePaymentRequestParams matches the OpenAPI DeclinePaymentRequestRequest schema.
type DeclinePaymentRequestParams struct {
	To               string  `json:"to" required:"true"`
	RequestMessageID string  `json:"request_message_id" required:"true"`
	SendAt           *string `json:"send_at,omitempty"`
}

// SendScheduledCallParams matches the OpenAPI SendScheduledCallRequest schema.
type SendScheduledCallParams struct {
	To                   string  `json:"to" required:"true"`
	ScheduledTimestampMs int64   `json:"scheduled_timestamp_ms" required:"true"`
	CallType             string  `json:"call_type,omitempty"`
	Title                *string `json:"title,omitempty"`
	SendAt               *string `json:"send_at,omitempty"`
}

// SendScheduledCallEditParams matches the OpenAPI SendScheduledCallEditRequest schema.
type SendScheduledCallEditParams struct {
	To                     string  `json:"to" required:"true"`
	ScheduledCallMessageID string  `json:"scheduled_call_message_id" required:"true"`
	EditType               string  `json:"edit_type,omitempty"`
	SendAt                 *string `json:"send_at,omitempty"`
}
