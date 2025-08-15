package app.model;

public class HealthResponse {
    private String status;
    private String service;
    private String ts;

    public HealthResponse() {}

    public HealthResponse(String status, String service, String ts) {
        this.status = status;
        this.service = service;
        this.ts = ts;
    }

    public String getStatus() { return status; }
    public void setStatus(String status) { this.status = status; }
    public String getService() { return service; }
    public void setService(String service) { this.service = service; }
    public String getTs() { return ts; }
    public void setTs(String ts) { this.ts = ts; }
}
