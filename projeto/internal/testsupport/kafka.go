//go:build integration

// Package testsupport reúne o que os testes de integração de vários pacotes usam.
package testsupport

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"testing"
	"time"

	dockercontainer "github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/exec"
	"github.com/testcontainers/testcontainers-go/wait"
)

// StartKafka sobe um Kafka descartável com os tópicos informados e devolve o seu endereço. O Kafka informa aos
// clientes o próprio endereço, por isso a porta precisa ser escolhida antes.
func StartKafka(t *testing.T, topics ...string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	address := fmt.Sprintf("127.0.0.1:%d", port)

	container, err := testcontainers.Run(context.Background(), "apache/kafka:4.1.0",
		testcontainers.WithExposedPorts("9092/tcp"),
		testcontainers.WithHostConfigModifier(func(host *dockercontainer.HostConfig) {
			host.PortBindings = network.PortMap{
				network.MustParsePort("9092/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: strconv.Itoa(port)}},
			}
		}),
		testcontainers.WithEnv(map[string]string{
			"KAFKA_NODE_ID":                          "1",
			"KAFKA_PROCESS_ROLES":                    "broker,controller",
			"KAFKA_LISTENERS":                        "PLAINTEXT://:9092,INTERNAL://:19092,CONTROLLER://:9093",
			"KAFKA_ADVERTISED_LISTENERS":             "PLAINTEXT://" + address + ",INTERNAL://localhost:19092",
			"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP":   "PLAINTEXT:PLAINTEXT,INTERNAL:PLAINTEXT,CONTROLLER:PLAINTEXT",
			"KAFKA_INTER_BROKER_LISTENER_NAME":       "INTERNAL",
			"KAFKA_CONTROLLER_LISTENER_NAMES":        "CONTROLLER",
			"KAFKA_CONTROLLER_QUORUM_VOTERS":         "1@localhost:9093",
			"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR": "1",
			"KAFKA_AUTO_CREATE_TOPICS_ENABLE":        "false",
		}),
		testcontainers.WithWaitStrategy(wait.ForLog("Kafka Server started").WithStartupTimeout(time.Minute)),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("subir o Kafka: %v", err)
	}

	for _, topic := range topics {
		code, output, err := container.Exec(context.Background(), []string{"/opt/kafka/bin/kafka-topics.sh",
			"--bootstrap-server", "localhost:19092", "--create", "--topic", topic, "--partitions", "3"}, exec.Multiplexed())
		if err != nil {
			t.Fatal(err)
		}
		if code != 0 {
			text, _ := io.ReadAll(output)
			t.Fatalf("criar o tópico %s: %s", topic, text)
		}
	}
	return address
}
