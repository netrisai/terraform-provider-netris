/*
Copyright 2021. Netris, Inc.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package port

import "github.com/netrisai/netriswebapi/v2/types/port"

var (
	ValidateBreakout = validateBreakout
	ValidateAutoneg  = validateAutoneg
	ValidateSpeed    = validateSpeed
	ValidateFec      = validateFec
)

func Default() *port.PortUpdate {
	return portDefault()
}

func SpeedValue(speed string) string {
	return speedMap[speed]
}

func SpeedName(value string) string {
	return speedMapReversed[value]
}
