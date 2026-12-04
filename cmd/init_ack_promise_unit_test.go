package cmd

import "testing"

// The ACK promise deliberately reuses the operator stage image. If someone
// points it at a different image, this fails so they make that choice on purpose.
func TestAckPromiseUsesTheOperatorStageImage(t *testing.T) {
	if ackContainerImage != operatorContainerImage {
		t.Fatalf("ackContainerImage = %q, want the operator image %q", ackContainerImage, operatorContainerImage)
	}
}
