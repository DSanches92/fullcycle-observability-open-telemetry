package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

type WeatherRequest struct {
	CEP string `json:"cep"`
}

type WeatherResponse struct {
	City  string  `json:"city"`
	TempC float64 `json:"temp_C"`
	TempF float64 `json:"temp_F"`
	TempK float64 `json:"temp_K"`
}

type ErrorResponse struct {
	Message string `json:"message"`
}

type ViaCEPResponse struct {
	Localidade string `json:"localidade"`
	Erro       string `json:"erro"`
}

type WeatherAPIResponse struct {
	Current struct {
		TempC float64 `json:"temp_c"`
	} `json:"current"`
}

var (
	weatherAPIKey = getEnv("WEATHER_API_KEY", "")
	tracer        = otel.Tracer("service-b")
	cepRegex      = regexp.MustCompile(`^\d{8}$`)
)

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func initTracer(ctx context.Context) (*sdktrace.TracerProvider, error) {
	exporter, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(getEnv("OTEL_EXPORTER_OTLP_ENDPOINT", "otel-collector:4317")),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, err
	}

	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName("service-b"),
		),
	)
	if err != nil {
		return nil, err
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	return tp, nil
}

func validateCEP(cep string) bool {
	return cepRegex.MatchString(cep)
}

func fetchCityFromViaCEP(ctx context.Context, cep string) (string, error) {
	ctx, span := tracer.Start(ctx, "viacep-lookup")
	defer span.End()

	span.SetAttributes(attribute.String("cep", cep))

	client := &http.Client{
		Transport: otelhttp.NewTransport(http.DefaultTransport),
		Timeout:   5 * time.Second,
	}

	url := "https://viacep.com.br/ws/" + cep + "/json/"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		span.RecordError(err)
		return "", err
	}

	resp, err := client.Do(req)
	if err != nil {
		span.RecordError(err)
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		span.RecordError(err)
		return "", err
	}

	var viaCEPResp ViaCEPResponse
	if err := json.Unmarshal(body, &viaCEPResp); err != nil {
		span.RecordError(err)
		return "", err
	}

	if viaCEPResp.Erro == "true" || viaCEPResp.Localidade == "" {
		span.SetAttributes(attribute.String("error", errNotFound.msg))
		return "", errNotFound
	}

	span.SetAttributes(attribute.String("city", viaCEPResp.Localidade))
	return viaCEPResp.Localidade, nil
}

func fetchTemperatureFromWeatherAPI(ctx context.Context, city string) (float64, error) {
	ctx, span := tracer.Start(ctx, "weatherapi-lookup")
	defer span.End()

	span.SetAttributes(attribute.String("city", city))

	if weatherAPIKey == "" {
		span.RecordError(errMissingAPIKey)
		return 0, errMissingAPIKey
	}

	client := &http.Client{
		Transport: otelhttp.NewTransport(http.DefaultTransport),
		Timeout:   5 * time.Second,
	}

	url := "https://api.weatherapi.com/v1/current.json?key=" + weatherAPIKey + "&q=" + city + "&aqi=no"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		span.RecordError(err)
		return 0, err
	}

	resp, err := client.Do(req)
	if err != nil {
		span.RecordError(err)
		return 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		span.RecordError(err)
		return 0, err
	}

	var weatherResp WeatherAPIResponse
	if err := json.Unmarshal(body, &weatherResp); err != nil {
		span.RecordError(err)
		return 0, err
	}

	span.SetAttributes(attribute.Float64("temp_c", weatherResp.Current.TempC))
	return weatherResp.Current.TempC, nil
}

var (
	errNotFound       = &customError{code: 404, msg: "can not find zipcode"}
	errInvalidZipcode = &customError{code: 422, msg: "invalid zipcode"}
	errMissingAPIKey  = &customError{code: 500, msg: "WEATHER_API_KEY not configured"}
)

type customError struct {
	code int
	msg  string
}

func (e *customError) Error() string {
	return e.msg
}

func handleWeather(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "handle-weather-request")
	defer span.End()

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read body", http.StatusBadRequest)
		return
	}

	var req WeatherRequest
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	span.SetAttributes(attribute.String("cep", req.CEP))

	if !validateCEP(req.CEP) {
		span.SetAttributes(attribute.String("error", errInvalidZipcode.msg))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(errInvalidZipcode.code)
		json.NewEncoder(w).Encode(ErrorResponse{Message: errInvalidZipcode.msg})
		return
	}

	city, err := fetchCityFromViaCEP(ctx, req.CEP)
	if err != nil {
		if ce, ok := err.(*customError); ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(ce.code)
			json.NewEncoder(w).Encode(ErrorResponse{Message: ce.msg})
		} else {
			span.RecordError(err)
			http.Error(w, "Internal error", http.StatusInternalServerError)
		}
		return
	}

	tempC, err := fetchTemperatureFromWeatherAPI(ctx, city)
	if err != nil {
		if ce, ok := err.(*customError); ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(ce.code)
			json.NewEncoder(w).Encode(ErrorResponse{Message: ce.msg})
		} else {
			span.RecordError(err)
			http.Error(w, "Internal error", http.StatusInternalServerError)
		}
		return
	}

	tempF := tempC*1.8 + 32
	tempK := tempC + 273

	resp := WeatherResponse{
		City:  city,
		TempC: tempC,
		TempF: tempF,
		TempK: tempK,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func main() {
	ctx := context.Background()

	tp, err := initTracer(ctx)
	if err != nil {
		log.Fatalf("falha ao inicializar o tracer: %v", err)
	}
	defer func() {
		if err := tp.Shutdown(ctx); err != nil {
			log.Printf("erro ao finalizar o tracer provider: %v", err)
		}
	}()

	mux := http.NewServeMux()
	mux.Handle("/weather", otelhttp.NewHandler(http.HandlerFunc(handleWeather), "weather-handler"))

	port := getEnv("PORT", "8081")
	log.Printf("serviço B inicializado na porta %s", port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}
