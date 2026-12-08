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
	// 세션이 없거나 만료됨. GUI 는 이 코드를 받으면 로그인 화면으로 이동한다
	INVALID_TOKEN = NewBaseResponse(6)
	// 아이디 또는 비밀번호가 틀림
	INVALID_LOGIN = NewBaseResponse(7)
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
