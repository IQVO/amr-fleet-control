Feature: amr-fleet-control assigns legs to robots and keeps them out of each other's way
  The rules are the amr-fleet-control context page's responsibilities 1-6 and plan 03's
  decisions D3-D19. Floors: the example floor (config/map.example.yaml) and a corridor S1-M1-M2-S2
  with a bypass S1-B1-B2-S2.

  Scenario: a leg goes to the nearest robot and ends exactly once
    Given the example floor
    And robot "R1" is online at "P1" with 90% battery
    And robot "R2" is online at "P3" with 90% battery
    When container "C1" is requested from "ST1" to "ASRS1-IN1"
    Then the leg of "C1" is assigned to "R1"
    When robot "R1" drives its orders to the end
    Then the leg of "C1" is "DONE"
    And 1 "LegAssigned" event was published for "C1"
    And 1 "ContainerPickedUp" event was published for "C1"
    And 1 "LegCompleted" event was published for "C1"
    And 0 "LegFailed" events were published for "C1"
    And robot "R1" stands on "P2"

  Scenario: a robot below the charge threshold is never assigned and charges first
    Given the example floor
    And robot "R1" is online at "P1" with 15% battery
    When container "C1" is requested from "ST1" to "ASRS1-IN1"
    Then the leg of "C1" is "QUEUED"
    And robot "R1" was sent to "CH1"
    When robot "R1" drives its orders to the end
    And robot "R1" charges to 80%
    Then the leg of "C1" is assigned to "R1"

  Scenario: a robot waits where another robot holds its next node
    Given the example floor
    And robot "R1" is online at "ASRS1-OUT1" with 90% battery
    And robot "R2" is online at "P2" with 90% battery
    And robot "R1" acknowledges its order
    When container "C1" is requested from "ASRS1-OUT1" to "ST1"
    And robot "R2" acknowledges its order
    And robot "R2" reaches route index 1
    Then robot "R2" waits for "A" held by "R1"
    When robot "R1" drives its orders to the end
    Then robot "R2" is no longer waiting

  Scenario: a deadlock is published once and resolved by re-routing the youngest leg
    Given the corridor floor with a bypass
    And robot "R1" is online at "S1" with 90% battery
    And robot "R2" is online at "S2" with 90% battery
    When container "C1" is requested from "S1" to "S2"
    And container "C2" is requested from "S2" to "S1"
    And robot "R1" acknowledges its order
    And robot "R2" acknowledges its order
    And robot "R1" reaches route index 1
    And robot "R2" reaches route index 1
    Then 1 deadlock was published
    And robot "R2" was sent to "S1" through "B2"

  Scenario: a deadlock that cannot be re-routed fails the youngest leg ROBOT_BLOCKED
    Given the corridor floor without a bypass
    And robot "R1" is online at "S1" with 90% battery
    And robot "R2" is online at "S2" with 90% battery
    When container "C1" is requested from "S1" to "S2"
    And container "C2" is requested from "S2" to "S1"
    And robot "R1" acknowledges its order
    And robot "R2" acknowledges its order
    And robot "R1" reaches route index 1
    And robot "R2" reaches route index 1
    And 61 seconds pass
    Then the leg of "C2" failed with "ROBOT_BLOCKED"
    And the leg of "C1" is "ASSIGNED"

  Scenario: a queued leg is cancelled at once and a picked-up leg cannot be
    Given the example floor
    And robot "R1" is online at "P1" with 90% battery
    When container "C1" is requested from "ST1" to "ASRS1-IN1"
    And container "C2" is requested from "ST2" to "ASRS1-IN2"
    And the leg of "C2" is cancelled
    Then the leg of "C2" failed with "CANCELLED"
    When robot "R1" drives its order up to the pickup
    Then cancelling the leg of "C1" is refused with "leg-not-cancellable"

  Scenario: a rejected order fails its leg once
    Given the example floor
    And robot "R1" is online at "P1" with 90% battery
    When container "C1" is requested from "ST1" to "ASRS1-IN1"
    And robot "R1" rejects its order with "INVALID_ORDER"
    Then the leg of "C1" failed with "ORDER_REJECTED"
    And 1 "LegFailed" event was published for "C1"

  Scenario: a robot that stops reporting fails its leg ROBOT_OFFLINE
    Given the example floor
    And robot "R1" is online at "P1" with 90% battery
    When container "C1" is requested from "ST1" to "ASRS1-IN1"
    And robot "R1" acknowledges its order
    And 91 seconds pass
    And 61 seconds pass
    Then the leg of "C1" failed with "ROBOT_OFFLINE"

  Scenario: a robot in a protective field is HELD and fails its leg ROBOT_BLOCKED after the timeout
    Given the example floor
    And robot "R1" is online at "P1" with 90% battery
    When container "C1" is requested from "ST1" to "ASRS1-IN1"
    And robot "R1" acknowledges its order
    And robot "R1" reports a protective field violation
    Then robot "R1" is "HELD"
    When 60 seconds pass
    Then the leg of "C1" is "ASSIGNED"
    When 1 second passes
    Then the leg of "C1" failed with "ROBOT_BLOCKED" because of "SAFETY_FIELD_VIOLATION"

  Scenario: the fleet lists its areas with their limits and the robots inside them
    Given a floor with the areas "DOCK" and "AISLE"
    And robot "R1" is online at "P1" with 90% battery
    And robot "R2" is online at "P2" with 90% battery
    Then the fleet lists area "AISLE" as "SHARED" without limits and nobody inside
    And the fleet lists area "DOCK" as "ROBOT_ONLY" limited to 0.5 m/s and 2 robots with "R1" and "R2" inside

  Scenario: the third robot waits outside a two-robot area
    Given the hall floor
    And robot "R3" is online at "S1" with 90% battery
    When container "C1" is requested from "S1" to "S2"
    Then the leg of "C1" is assigned to "R3"
    When robot "R2" is online at "B2" with 90% battery
    And robot "R1" is online at "B1" with 90% battery
    And robot "R3" acknowledges its order
    And robot "R3" reaches route index 1
    Then robot "R3" waits for "M1" held by "R1"
    And robot "R3" was sent 1 order
    And the fleet lists area "HALL" as "ROBOT_ONLY" without a speed limit and 2 robots with "R1" and "R2" inside
    When container "C2" is requested from "S2" to "ST9"
    Then the leg of "C2" is assigned to "R1"
    When robot "R1" drives its order up to the pickup
    Then robot "R3" is no longer waiting
    And robot "R3" was sent 2 orders

  # carry (Task 10 review): the acceptance rows the scenarios above leave unpinned.
  Scenario: a second leg for a container that already has an open leg is refused at once
    Given the example floor
    And robot "R1" is online at "P1" with 90% battery
    When container "C1" is requested from "ST1" to "ASRS1-IN1"
    Then requesting container "C1" from "ST2" to "ASRS1-IN2" is refused with "container-busy"
    And the leg of "C1" is assigned to "R1"
    And 1 "LegAssigned" event was published for "C1"

  Scenario: a robot that stops reporting leaves the fleet capacity once
    Given the example floor
    And robot "R1" is online at "P1" with 90% battery
    And robot "R2" is online at "P3" with 90% battery
    When 91 seconds pass while only robot "R1" reports
    Then exactly 1 capacity change was published meanwhile, with 1 robot online and 1 available

  Scenario: a leg from an AS/RS port to a station is driven to the end
    Given the example floor
    And robot "R1" is online at "P1" with 90% battery
    When container "C3" is requested from "ASRS1-OUT1" to "ST1"
    Then the leg of "C3" is assigned to "R1"
    When robot "R1" drives its orders to the end
    Then the leg of "C3" is "DONE"
    And 1 "ContainerPickedUp" event was published for "C3"
    And 1 "LegCompleted" event was published for "C3"
    And 0 "LegFailed" events were published for "C3"

  Scenario: closing an empty area: it is closed after one tick and takes no new leg
    Given the closing floor
    And robot "R1" is online at "P1" with 90% battery
    When the area "HALL" is closed as "cl-1" because of "floor maintenance"
    Then the closure "cl-1" is "CLEARING"
    When 1 second passes
    Then the closure "cl-1" is "CLOSED"
    And 1 "TrafficAreaClosed" fact was published for area "HALL"
    And requesting container "C1" from "S1" to "DOCK" is refused with "area-closed"
    And requesting container "C2" from "DOCK" to "S2" is refused with "area-closed"
    And requesting container "C3" from "S1" to "S2" is accepted

  Scenario: a robot inside leaves, a crossing robot waits outside, and the area closes after the drain
    Given the closing floor
    And robot "R2" is online at "B1" with 90% battery
    And robot "R3" is online at "P1" with 90% battery
    When container "C1" is requested from "S1" to "S2"
    Then the leg of "C1" is assigned to "R3"
    When robot "R3" drives its order up to the pickup
    And the area "HALL" is closed as "cl-1" because of "floor maintenance"
    And 1 second passes
    Then robot "R2" was sent to "P2"
    And the closure "cl-1" is "CLEARING"
    When robot "R3" reaches route index 2
    Then robot "R3" waits for "M1" because the area "HALL" is closing
    When robot "R2" drives its orders to the end
    And 1 second passes
    Then the closure "cl-1" is "CLOSED"
    And 1 "TrafficAreaClosed" fact was published for area "HALL"
    And robot "R3" waits for "M1" because the area "HALL" is closing

  Scenario: a held robot inside keeps the area clearing and the stall names it once
    Given the closing floor
    And robot "R2" is online at "B1" with 90% battery
    When the area "HALL" is closed as "cl-1" because of "floor maintenance"
    And 1 second passes
    And robot "R2" acknowledges its order
    And robot "R2" reports a protective field violation
    Then robot "R2" is "HELD"
    When 59 seconds pass
    Then 0 "TrafficAreaClearanceStalled" facts were published for area "HALL"
    When 1 second passes
    Then 1 "TrafficAreaClearanceStalled" fact was published for area "HALL"
    And the clearance stall of area "HALL" names robot "R2" only
    And the closure "cl-1" is "CLEARING"
    When 5 seconds pass
    Then 1 "TrafficAreaClearanceStalled" fact was published for area "HALL"

  Scenario: reopening an area releases the leg that waited for it
    Given the closing floor
    And robot "R1" is online at "P1" with 90% battery
    When container "C1" is requested from "S1" to "S2"
    Then the leg of "C1" is assigned to "R1"
    When container "C2" is requested from "S2" to "DOCK"
    Then the leg of "C2" is "QUEUED"
    When the area "HALL" is closed as "cl-1" because of "floor maintenance"
    And 1 second passes
    And robot "R4" is online at "P2" with 90% battery
    Then the leg of "C2" is "QUEUED"
    And requesting container "C3" from "S1" to "DOCK" is refused with "area-closed"
    When the closure "cl-1" is reopened
    Then the leg of "C2" is assigned to "R4"
    And 1 "TrafficAreaReopened" fact was published for area "HALL"
    And the closure "cl-1" is "OPEN"
    And requesting container "C3" from "S1" to "DOCK" is accepted
