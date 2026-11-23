-- Register the explicit timeline compiler without changing frozen old facts.
ALTER TABLE workflow_platform_repair_commands
 DROP CONSTRAINT workflow_platform_repair_commands_compiler_rule_check,
 ADD CONSTRAINT workflow_platform_repair_commands_compiler_rule_check
 CHECK(compiler_rule IN ('shot-compiler-v1','marketing-profile-v1','voice-timeline-v1'));

ALTER TABLE ai_repair_execution_authorities
 DROP CONSTRAINT ai_repair_execution_authorities_compiler_rule_check,
 ADD CONSTRAINT ai_repair_execution_authorities_compiler_rule_check
 CHECK(compiler_rule IN ('shot-compiler-v1','marketing-profile-v1','voice-timeline-v1'));
