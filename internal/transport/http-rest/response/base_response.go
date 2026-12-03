package response

type BaseResponse struct {
	Result int `json:"result"`
	Data   any `json:"data"`
}

var (
	// user define stats
	SUCCESS      = NewBaseResponse(0)
	FAIL         = NewBaseResponse(1)
	INVAILD_DATA = NewBaseResponse(5)
)

func NewBaseResponse(result int) *BaseResponse {
	return &BaseResponse{
		Result: result,
	}
}

func (r *BaseResponse) Add(data any) *BaseResponse {
	n := NewBaseResponse(r.Result)
	n.Data = data
	return n
}
