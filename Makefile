# Binary name
BINARY = kubecarga

# Source directory
SRC_DIR = .

.PHONY: all build clean run test vet

all: build

build:
	@echo ">> Building the binary..."
	@go build -trimpath -o $(BINARY) $(SRC_DIR)

test:
	@echo ">> Running the tests..."
	@go test ./...

vet:
	@echo ">> Running go vet..."
	@go vet ./...

clean:
	@echo ">> Cleaning the binary..."
	@rm -f $(BINARY)

run: build
	@echo ">> Running the application..."
	@./$(BINARY) -kubeconfig $${KUBECONFIG:-$$HOME/.kube/config}
