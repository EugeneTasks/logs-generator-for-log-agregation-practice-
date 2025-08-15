package app.model;

public class ErrorResponse {
    private boolean ok;
    private String code;
    private String message;

    public ErrorResponse() {}

    public ErrorResponse(boolean ok, String code, String message) {
        this.ok = ok;
        this.code = code;
        this.message = message;
    }

    public boolean isOk() { return ok; }
    public void setOk(boolean ok) { this.ok = ok; }
    public String getCode() { return code; }
    public void setCode(String code) { this.code = code; }
    public String getMessage() { return message; }
    public void setMessage(String message) { this.message = message; }
}
