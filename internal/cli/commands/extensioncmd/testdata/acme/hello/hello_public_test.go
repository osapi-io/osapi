package hello_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"example.com/acme/hello"

	"github.com/osapi-io/osapi/pkg/sdk/extension/extensiontest"
)

type HelloPublicTestSuite struct {
	suite.Suite
}

// TestBehavior checks the definition, and runs each example on a fake host.
func (s *HelloPublicTestSuite) TestBehavior() {
	extensiontest.Check(s.T(), hello.Behavior)
}

func TestHelloPublicTestSuite(t *testing.T) {
	suite.Run(t, new(HelloPublicTestSuite))
}
